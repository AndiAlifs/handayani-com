package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"handayani-core/auth"
	"handayani-core/database"
	"handayani-core/handlers"
	"handayani-core/models"
	"handayani-core/observability"
	"handayani-core/seed"
	"handayani-core/utils"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	// Embeds the IANA timezone database in the binary so $TZ resolves to a
	// real zone. Load-bearing, not a nicety: the runtime image is alpine with
	// no tzdata, so without this time.Local is UTC whatever TZ says, and every
	// wall-clock rule silently runs seven or eight hours off. Quiet hours set
	// to 21:00-07:00 would hold messages from 04:00 to 14:00 local and release
	// them overnight — the exact opposite of what was configured — and the
	// instructors' 06:00 daily schedule would arrive at 13:00. Embedding
	// rather than installing tzdata keeps the image build hermetic, the same
	// reason the CA certs are copied from the build stage.
	_ "time/tzdata"
)

// main serves the gateway, or with the argument "migrate" brings the schema
// and seed data up to date and exits — what a Kubernetes init container runs
// before the gateway container starts.
func main() {
	if err := loadEnv(); err != nil {
		log.Fatal(err)
	}
	database.Connect()

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := setupDatabase(); err != nil {
			log.Fatalf("Setting up the database: %v", err)
		}
		log.Println("Database is up to date")
		return
	}
	if len(os.Args) > 1 {
		log.Fatalf("Unknown command %q (want no argument to serve, or \"migrate\")", os.Args[1])
	}

	// Locally and in compose the gateway sets the database up itself. In the
	// cluster the init container already did, so the pod sets
	// RUN_MIGRATIONS=false and starts straight away.
	if os.Getenv("RUN_MIGRATIONS") != "false" {
		if err := setupDatabase(); err != nil {
			log.Fatalf("Setting up the database: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracing := observability.SetupTracing(ctx)
	if observability.TracingEnabled() {
		database.EnableTracing()
	}

	if sqlDB, err := database.DB.DB(); err == nil {
		observability.RegisterDBStats(sqlDB)
	}
	handlers.InitWAHAMetrics()
	handlers.PrimeMetrics()
	if addr := observability.MetricsListenAddr(); addr != "" {
		if _, _, err := observability.StartMetricsServer(ctx, addr); err != nil {
			log.Printf("WARNING: metrics server failed to start on %s: %v", addr, err)
		}
	}

	// The background workers run in one pod at a time, the one holding the
	// worker lock (database/leader.go); the others serve requests only.
	//
	// Time-driven notifications (session reminders, the instructors' daily
	// schedule): every kind is off until a manager enables it, so this is
	// silent on a fresh install. And the outbound queue drainer: every
	// WhatsApp message is enqueued rather than sent inline, so it is what
	// actually delivers them, under the rate limits, jitter and quiet hours
	// that keep an unofficial WhatsApp account from being banned for looking
	// automated. Both stop when ctx ends, before the lock is handed on.
	database.StartWorkers(ctx, handlers.StartBackgroundWorkers)

	srv := &http.Server{
		Addr:              ":" + listenPort(),
		Handler:           newRouter(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("Server starting on %s...", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Serving: %v", err)
		}
	}()

	<-ctx.Done()
	stop()
	log.Println("Shutting down: finishing in-flight requests...")
	// Under Kubernetes' default 30 s grace period. Open event streams (the
	// WhatsApp screen) never go idle, so they are cut at the deadline; the
	// browser reconnects to another pod.
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Printf("Shutdown: %v; closing the remaining connections", err)
		_ = srv.Close()
	}
	traceCtx, traceCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := shutdownTracing(traceCtx); err != nil {
		log.Printf("Tracing shutdown: %v", err)
	}
	traceCancel()
	// ctx is done, so the workers have stopped (or are stopping) and
	// StartWorkers releases the worker lock for the next pod; give it a
	// moment before the connections close under it. Closing them releases
	// the lock in any case.
	time.Sleep(500 * time.Millisecond)
	if sqlDB, err := database.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
	log.Println("Stopped")
}

// setupDatabase migrates the schema and seeds it, under the migration lock so
// that several pods starting together do each step once.
func setupDatabase() error {
	return database.Setup(appModels(), func() error {
		// SEED_DEMO=true adds the demo dataset (local development, staging).
		// Without it only what every install needs is seeded, and the first
		// admin's password must come from SEED_ADMIN_PASSWORD.
		if err := seed.RunAll(os.Getenv("SEED_DEMO") == "true"); err != nil {
			return err
		}
		// The seeder inserts students directly, without page tokens or QR codes.
		if err := database.BackfillStudentTokens(); err != nil {
			log.Printf("Backfilling student tokens: %v", err)
		}
		// Renders each course's duration text from duration_value; needs the
		// course handler's renderer, which the database package cannot import.
		handlers.RenderLegacyCourseDurations()
		return nil
	})
}

// loadEnv reads .env (development) and checks the environment the gateway
// cannot run without. An error is fatal to startup.
func loadEnv() error {
	// Load .env file in development
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using environment variables")
	}

	// Fail fast rather than silently signing tokens with a weak/known key.
	if os.Getenv("JWT_SECRET") == "" {
		return errors.New("JWT_SECRET is required — set it in .env or the environment before starting")
	}

	// Warn rather than fail: the gateway is fully functional without it, only
	// the student page link is not composable.
	if os.Getenv("PUBLIC_BASE_URL") == "" {
		log.Println("WARNING: PUBLIC_BASE_URL is unset — student page links will be relative and WhatsApp delivery will send a broken URL")
	}
	return nil
}

// appModels is every table this service owns and AutoMigrates.
func appModels() []interface{} {
	return []interface{}{
		&models.User{},
		&models.Attendance{},
		&models.LeaveRequest{},
		&models.OfficeLocation{},
		&models.ManagerOffice{},
		&models.SystemSettings{},
		&models.Student{},
		&models.StudentSession{},
		&models.LearningPlan{},
		&models.EmployeeProfile{},
		&models.EmployeeCompensation{},
		&models.PayComponent{},
		&models.EmployeeComponent{},
		&models.WhatsAppSession{},
		&models.WhatsAppMessageLog{},
		&models.WhatsAppConfig{},
		&models.ChatbotConversation{},
		&models.ChatbotMessage{},
		&models.NotificationSchedule{},
		&models.WhatsAppSendPolicy{},
		&models.WhatsAppOptOut{},
		&models.AIConfig{},
		&models.CourseMaterial{},
		&models.MaterialFile{},
		&models.SessionFeedback{},
		&models.CourseCategory{},
		&models.InstructorProfile{},
		&models.InstructorScheduleSlot{},
		&models.InstructorCourse{},
	}
}

// listenPort is PORT, defaulting to the 8080 the Angular environment expects.
func listenPort() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	return port
}

// newRouter builds the gin engine with every route and middleware. It reads
// the database (the WhatsApp config resolves "stored override, else
// environment"), so it runs after the DB is connected and migrated.
func newRouter() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(observability.GinAccessLogger())
	r.Use(observability.OtelGinMiddleware("core"))
	r.Use(observability.GinMiddleware())

	// c.ClientIP() drives the public rate limiter. Without this, every request
	// behind TLS termination looks like it came from the proxy and they all
	// share one budget. TRUSTED_PROXIES is a comma-separated list of proxy
	// CIDRs; unset means "trust nothing", correct for direct local runs.
	if tp := os.Getenv("TRUSTED_PROXIES"); tp != "" {
		if err := r.SetTrustedProxies(strings.Split(tp, ",")); err != nil {
			log.Printf("WARNING: invalid TRUSTED_PROXIES %q: %v", tp, err)
		}
	} else {
		// Explicit, rather than Gin's default of trusting every proxy.
		_ = r.SetTrustedProxies(nil)
	}

	// CORS config to allow frontend to communicate
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"http://localhost:4200", "http://43.163.107.154"},
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Public routes. Account creation is intentionally NOT public — managers
	// create users via the gated POST /api/admin/users (handlers.CreateUser),
	// which forces role=employee. A public self-registration endpoint that
	// honoured a client-supplied role allowed anonymous privilege escalation.
	r.POST("/api/login", handlers.Login)

	// Protected routes
	protected := r.Group("/api")
	protected.Use(auth.AuthMiddleware())
	{
		protected.POST("/clock-in", handlers.ClockIn)
		protected.POST("/clock-out", handlers.ClockOut)
		protected.POST("/leave", handlers.CreateLeaveRequest)
		protected.GET("/office-location", handlers.GetOfficeLocation)
		protected.GET("/my-attendance/today", handlers.GetTodayAttendance)
		protected.GET("/my-attendance/history", handlers.GetMyAttendanceHistory)
		protected.GET("/my-leave/today", handlers.GetTodayLeave)
		protected.GET("/my-leave/history", handlers.GetMyLeaveHistory)
		protected.GET("/my-offices", handlers.GetEmployeeOffices)

		// Manager routes
		admin := protected.Group("/admin")
		admin.Use(auth.ManagerMiddleware())
		{
			admin.GET("/records", handlers.GetAllRecords)
			admin.GET("/leaves", handlers.GetAllLeaveRequests)
			admin.PATCH("/leave/:id", handlers.UpdateLeaveStatus)
			admin.POST("/users", handlers.CreateUser)
			admin.GET("/employees", handlers.GetAllEmployees)
			admin.POST("/employees", handlers.CreateEmployee)
			admin.PUT("/employees/:id", handlers.UpdateEmployee)
			admin.DELETE("/employees/:id", handlers.DeleteEmployee)
			admin.GET("/pending-clockins", handlers.GetPendingClockIns)
			admin.PATCH("/clockin/:id", handlers.UpdateClockInStatus)
			admin.GET("/daily-attendance", handlers.GetDailyAttendanceDashboard)

			// Office Management Routes
			admin.GET("/offices", handlers.GetAllOffices)
			admin.POST("/offices", handlers.CreateOffice)
			admin.PUT("/offices/:id", handlers.UpdateOffice)
			admin.DELETE("/offices/:id", handlers.DeleteOffice)
			admin.GET("/my-offices", handlers.GetManagerOffices)
			admin.POST("/offices/assign", handlers.AssignOfficeToManager)
			admin.POST("/offices/unassign", handlers.UnassignOfficeFromManager)

			// System Settings Routes
			admin.GET("/settings", handlers.GetSystemSettings)
			admin.GET("/settings/session-duration", handlers.GetSessionDuration)
			admin.PUT("/settings/session-duration", handlers.UpdateSessionDuration)
			admin.GET("/settings/minimum-work-hours", handlers.GetMinimumWorkHours)
			admin.PUT("/settings/minimum-work-hours", handlers.UpdateMinimumWorkHours)
			admin.GET("/settings/quota-presets", handlers.GetQuotaPresetsSetting)
			admin.PUT("/settings/quota-presets", handlers.UpdateQuotaPresets)
			// Notification catalogue: every message the system can send, its
			// wording, and its on/off switch. Replaces the one-off
			// welcome-template endpoints.
			admin.GET("/notifications", handlers.ListNotifications)
			admin.PUT("/notifications/:type", handlers.UpdateNotification)

			// Curriculum + pre-read files. Writes are manager-only; the read
			// lives on the shared /api/materials below because instructors
			// need it too and the two role middlewares each admit one role.
			admin.POST("/materials", handlers.AdminCreateMaterial)
			admin.PUT("/materials/:id", handlers.AdminUpdateMaterial)
			admin.DELETE("/materials/:id", handlers.AdminDeleteMaterial)
			admin.POST("/materials/:id/files", handlers.AdminUploadMaterialFile)
			admin.DELETE("/material-files/:id", handlers.AdminDeleteMaterialFile)

			// Student Management (admin-owned)
			admin.POST("/students", handlers.AdminCreateStudent)
			admin.GET("/students", handlers.AdminGetStudents)
			admin.GET("/students/roster.xlsx", handlers.AdminExportStudentRoster)
			admin.PUT("/students/:id", handlers.AdminUpdateStudent)
			admin.PUT("/students/:id/adjust-quota", handlers.AdminAdjustStudentQuota)
			admin.PUT("/students/:id/archive", handlers.AdminArchiveStudent)
			admin.PUT("/students/:id/reassign", handlers.AdminReassignStudent)
			admin.GET("/students/:id/sessions", handlers.AdminGetStudentSessions)
			admin.POST("/sessions/:id/force-close", handlers.AdminForceCloseSession)

			// Student page link (QR) issuance. rotate-token regenerates the
			// page token only — the QR code is permanent.
			admin.GET("/students/:id/link", handlers.AdminGetStudentLink)
			admin.POST("/students/:id/resend-link", handlers.AdminResendStudentLink)
			admin.POST("/students/:id/rotate-token", handlers.AdminRotateStudentToken)

			// Learning Plan Management (admin-owned)
			admin.POST("/learning-plans", handlers.AdminCreateLearningPlan)
			admin.GET("/learning-plans", handlers.AdminGetLearningPlans)
			admin.POST("/learning-plans/bulk", handlers.AdminBulkCreateLearningPlan)
			admin.PUT("/learning-plans/:id", handlers.AdminUpdateLearningPlan)
			admin.DELETE("/learning-plans/:id", handlers.AdminDeleteLearningPlan)

			// Instructor Insight
			admin.GET("/instructors", handlers.AdminListInstructors)
			admin.GET("/instructor-load", handlers.AdminGetInstructorLoad)
		}

		// Instructor routes
		instructorGroup := protected.Group("/instructor")
		instructorGroup.Use(auth.InstructorMiddleware())
		{
			instructorGroup.GET("/students", handlers.GetStudents)
			instructorGroup.GET("/students/:id/sessions", handlers.GetStudentSessions)

			instructorGroup.GET("/schedule", handlers.GetLearningPlans)
			instructorGroup.PUT("/schedule/:id", handlers.UpdateLearningPlan)

			instructorGroup.GET("/scan/:code", handlers.ResolveScan)

			instructorGroup.POST("/session/start", handlers.StartStudentSession)
			instructorGroup.POST("/session/end", handlers.EndStudentSession)
			instructorGroup.GET("/session/active", handlers.GetActiveStudentSession)

			instructorGroup.GET("/quota-presets", handlers.GetQuotaPresets)
		}

		// Readable by ANY authenticated staff member. Deliberately not under
		// /api/admin or /api/instructor: ManagerMiddleware and
		// InstructorMiddleware each admit exactly one role, so a manager gets
		// 403 from the instructor group and vice versa — neither group can
		// serve both audiences.
		protected.GET("/materials", handlers.ListMaterials)
		protected.GET("/material-files/:id", handlers.StaffGetMaterialFile)
		protected.GET("/session-feedback", handlers.ListSessionFeedback)
	}

	// ── Knowledge-base content (migrated from the FastAPI service) ──────────
	// These speak camelCase with bare JSON bodies to match the Angular contract.
	// Public groups live on the root engine so the /api AuthMiddleware group
	// above does not force auth onto them.
	r.GET("/api/health", handlers.Health)
	r.GET("/api/ready", handlers.Ready)

	// ── Public student page (no auth) ───────────────────────────────────────
	// On the root engine so the /api AuthMiddleware group does not force auth
	// onto it. Rate-limited: anonymous and hits the database.
	//
	// The per-IP budget is generous because Indonesian students overwhelmingly
	// share one carrier-NAT/Wi-Fi IP, and a single page open costs several
	// requests (page + qr.png). The two sensitive endpoints don't lean on this
	// coarse cap: unlock has a per-token 5/hour limiter and login a per-IP
	// 20/15min one, so raising the shared budget helps real users without
	// widening enumeration.
	pub := r.Group("/api/public")
	pub.Use(utils.RateLimit(60))
	{
		pub.POST("/student-login", handlers.PublicStudentLogin)
		pub.GET("/students/:token", handlers.PublicStudentPage)
		pub.POST("/students/:token/unlock", handlers.PublicStudentUnlock)
		pub.GET("/students/:token/qr.png", handlers.PublicStudentQR)

		// The student's own write surface. All gated by the same signed unlock
		// cookie the page uses, and each re-derives the student from the URL
		// token rather than trusting an id in the body.
		pub.POST("/students/:token/session/start", handlers.PublicStudentStartSession)
		pub.POST("/students/:token/sessions/:id/feedback", handlers.PublicStudentSubmitFeedback)
		pub.GET("/students/:token/material-files/:id", handlers.PublicStudentMaterialFile)

		// The landing page's sign-up form: creates a CRM lead and, when the
		// lead_welcome notification is on, has Yani greet them on WhatsApp.
		// Has its own per-IP cap on successful sign-ups on top of this group's.
		pub.POST("/leads", handlers.PublicCreateLead)
	}

	// Courses & mechanisms — GET is public (the landing page reads them); writes
	// are manager-only, matching the CRM/sessions groups below.
	r.GET("/api/courses", handlers.ListCourses)
	r.GET("/api/mechanisms", handlers.ListMechanisms)
	// Category master: public because the landing page reads its icons,
	// taglines and tab order. Course artwork is public for the same reason.
	r.GET("/api/course-categories", handlers.ListCourseCategories)
	r.GET("/api/courses/:id/image", handlers.GetCourseImage)

	courses := r.Group("/api/courses")
	courses.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		courses.POST("", handlers.CreateCourse)
		courses.PUT("/:id", handlers.UpdateCourse)
		courses.DELETE("/:id", handlers.DeleteCourse)
		courses.POST("/:id/image", handlers.UploadCourseImage)
	}

	categories := r.Group("/api/course-categories")
	categories.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		categories.POST("", handlers.CreateCourseCategory)
		categories.PUT("/:id", handlers.UpdateCourseCategory)
		categories.DELETE("/:id", handlers.DeleteCourseCategory)
	}

	// Instructors. The landing page's masked read is public; everything else
	// is manager-only. Before this group existed the dashboard's schedule PUT
	// 404'd and ApiService silently echoed the payload back, so the grid
	// looked saved and nothing was ever written.
	r.GET("/api/instructors/schedule/public", handlers.ListPublicInstructorSchedules)

	instructors := r.Group("/api/instructors")
	instructors.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		instructors.GET("", handlers.ListInstructors)
		instructors.GET("/schedule", handlers.ListInstructorSchedules)
		instructors.POST("", handlers.CreateInstructor)
		instructors.PUT("/:id", handlers.UpdateInstructor)
		instructors.DELETE("/:id", handlers.DeleteInstructor)
		instructors.PUT("/:id/schedule", handlers.UpdateInstructorSchedule)
	}

	mechanisms := r.Group("/api/mechanisms")
	mechanisms.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		mechanisms.POST("", handlers.CreateMechanism)
		mechanisms.PUT("/:id", handlers.UpdateMechanism)
		mechanisms.DELETE("/:id", handlers.DeleteMechanism)
	}

	// CRM students — manager-only.
	crm := r.Group("/api/crm/students")
	crm.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		crm.GET("", handlers.ListStudentsCrm)
		crm.POST("", handlers.CreateStudentCrm)
		crm.PUT("/:id", handlers.UpdateStudentCrm)
		crm.DELETE("/:id", handlers.DeleteStudentCrm)
	}

	// Sessions — GET any-authenticated, writes manager-only; analyze is proxied
	// to the Python AI service. Analyze writes raw_notes and status and spends
	// the LLM budget, so it is limited to the two roles the Sesi screen admits
	// (an employee token used to reach it too).
	sessions := r.Group("/api/sessions")
	sessions.Use(auth.AuthMiddleware())
	{
		sessions.GET("", handlers.ListSessions)
		sessions.POST("", auth.ManagerMiddleware(), handlers.CreateSession)
		sessions.PUT("/:id", auth.ManagerMiddleware(), handlers.UpdateSession)
		sessions.DELETE("/:id", auth.ManagerMiddleware(), handlers.DeleteSession)
		sessions.POST("/:id/analyze", auth.RolesMiddleware("manager", "instructor"), handlers.ProxyToAI)
	}

	// RAG knowledge-sync — public, proxied to the Python AI service.
	r.GET("/api/rag/knowledge-sync", handlers.ProxyToAI)
	r.GET("/api/rag/knowledge-sync.json", handlers.ProxyToAI)

	// Payroll — manager-gated master data + runs (internal payroll module).
	handlers.RegisterPayrollRoutes(r)

	// WhatsApp (WAHA) — public HMAC-validated webhook + manager-only admin.
	// Config resolves as "stored override, else environment", so this must run
	// after the DB is connected and migrated.
	handlers.ReloadWAConfig()
	r.POST("/api/webhooks/whatsapp", handlers.WAWebhook)
	wa := r.Group("/api/admin/whatsapp")
	wa.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		wa.GET("/status", handlers.GetWhatsAppStatus)
		wa.POST("/start", handlers.StartWhatsApp)
		wa.POST("/stop", handlers.StopWhatsApp)
		wa.POST("/restart", handlers.RestartWhatsApp)
		wa.POST("/logout", handlers.LogoutWhatsApp)
		wa.GET("/qr", handlers.GetWhatsAppQR)
		wa.POST("/send-test", handlers.SendTestMessage)
		wa.GET("/messages", handlers.GetMessageLog)
		// Live status stream — replaces the dashboard's manual Refresh.
		wa.GET("/events", handlers.WhatsAppEvents)
		// Connection settings: repoint the gateway at a WAHA hosted elsewhere.
		wa.GET("/config", handlers.GetWhatsAppConfig)
		wa.PUT("/config", handlers.UpdateWhatsAppConfig)
		wa.DELETE("/config", handlers.ResetWhatsAppConfig)
		wa.POST("/config/test", handlers.TestWhatsAppConfig)
		// Outbound throttle: the limits, plus what the queue is doing now.
		wa.GET("/send-policy", handlers.GetSendPolicy)
		wa.PUT("/send-policy", handlers.UpdateSendPolicy)
		// Numbers that asked to stop receiving automated messages.
		wa.GET("/opt-outs", handlers.ListOptOuts)
		wa.POST("/opt-outs", handlers.CreateOptOut)
		wa.DELETE("/opt-outs/:id", handlers.DeleteOptOut)
	}

	// AI assistant settings. Its own group rather than a member of the
	// whatsapp one because the FastAPI service reads the same row for the
	// session-analysis feature, which has nothing to do with WhatsApp.
	ai := r.Group("/api/admin/ai")
	ai.Use(auth.AuthMiddleware(), auth.ManagerMiddleware())
	{
		ai.GET("/config", handlers.GetAIConfig)
		ai.PUT("/config", handlers.UpdateAIConfig)
		ai.DELETE("/config", handlers.ResetAIConfig)
		// Ask the assistant a question here rather than discovering what it
		// says by letting it answer a real student.
		ai.POST("/config/test", handlers.TestAIConfig)
	}

	// Front-door prefix aliases: the SPA calls /api/auth/* and /api/attendance/*,
	// which the old FastAPI gateway rewrote to this service's native /api/* routes.
	// (/api/admin/* and /api/instructor/* are served natively, so need no alias.)
	aliasToAPI := func(c *gin.Context) {
		c.Request.URL.Path = "/api" + c.Param("rest")
		r.HandleContext(c)
	}
	r.Any("/api/auth/*rest", aliasToAPI)
	r.Any("/api/attendance/*rest", aliasToAPI)

	primeAIProxyMetrics(r)
	return r
}

// primeAIProxyMetrics creates handayani_ai_proxy_errors_total at zero for
// every route served by ProxyToAI, read off the router so the list cannot
// drift from the registrations above.
func primeAIProxyMetrics(r *gin.Engine) {
	var routes []string
	for _, ri := range r.Routes() {
		if strings.HasSuffix(ri.Handler, ".ProxyToAI") {
			routes = append(routes, ri.Path)
		}
	}
	observability.PrimeAIProxyErrors(routes...)
}
