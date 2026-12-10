package handlers

// The notification catalogue: what the system can send, to whom, and on what
// trigger.
//
// The catalogue is CODE, the configuration is data. A notification type cannot
// be invented by inserting a row — the UI, the placeholders and the sender all
// have to exist for a type to mean anything — so notification_schedules holds
// only the parts a manager may change: on/off, the wording, and the lead time.
//
// Audience is fixed per type on purpose. A template written with {murid}
// retargeted at instructors produces nonsense, so the audience decides which
// placeholders are offered rather than the other way round.

import (
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

// Audiences.
const (
	AudienceStudent    = "student"
	AudienceInstructor = "instructor"
	// AudienceLead is a prospect from the website sign-up form: a CRM row, not
	// a student, so none of the student tokens (instructor, link, quota) exist.
	AudienceLead = "lead"
)

// Triggers. An event kind fires from a code path; a schedule kind needs the
// dispatcher's clock.
const (
	TriggerEvent    = "event"
	TriggerSchedule = "schedule"
)

// NotificationKind is one entry in the catalogue.
type NotificationKind struct {
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Audience    string `json:"audience"`
	Trigger     string `json:"trigger"`
	// Placeholders is what this kind actually substitutes. Shown in the editor
	// so a manager is never guessing which tokens exist for this audience.
	Placeholders []string `json:"placeholders"`
	// UsesLeadTime marks kinds where "how long before" is meaningful.
	UsesLeadTime bool `json:"usesLeadTime"`
	// DefaultLeadMinutes seeds a schedule kind the first time it is saved.
	DefaultLeadMinutes int `json:"defaultLeadMinutes"`
	// SendsQR marks kinds delivered as an image with the student's QR.
	SendsQR bool `json:"sendsQr"`
	// Default is the shipped wording, used until a manager edits it.
	Default string `json:"defaultTemplate"`
}

// Placeholder sets. Named rather than inlined so the same audience always
// offers the same tokens.
var (
	studentSessionTokens = []string{"{nama}", "{instruktur}", "{kursus}", "{tanggal}", "{jam}", "{materi}", "{pertemuan}", "{sisa_kuota}", "{satuan_kuota}"}
	studentBasicTokens   = []string{"{nama}", "{instruktur}", "{kursus}", "{link}"}
)

// NotificationCatalog is every notification the system knows how to send.
//
// Order is the order the settings screen renders, grouped loosely by when in a
// student's life they fire.
var NotificationCatalog = []NotificationKind{
	{
		Type:         NotifyLeadWelcome,
		Label:        "Sapaan calon murid dari website",
		Description:  "Dikirim otomatis saat calon murid mengisi formulir pendaftaran di website. Data mereka juga masuk ke kolom Prospek di CRM supaya tim bisa menindaklanjuti.",
		Audience:     AudienceLead,
		Trigger:      TriggerEvent,
		Placeholders: []string{"{nama}", "{kursus}"},
		// The number came from an anonymous web form, so it may not be the
		// sender's own. The closing line gives whoever actually owns it a
		// one-word way out, and STOP is honoured by the webhook before
		// anything else reads the reply.
		Default: `Halo {nama}, terima kasih sudah mendaftar di YPA Handayani Kendari!

Kursus yang Anda minati: {kursus}

Saya Yani, asisten AI dari YPA Handayani. Tim kami akan menghubungi Anda di nomor ini untuk membantu memilih jadwal dan menyelesaikan pendaftaran.

Ada pertanyaan soal kursus, biaya, atau jadwal? Balas saja pesan ini.

Bukan Anda yang mendaftar? Balas STOP, dan kami tidak akan mengirim pesan lagi.`,
	},
	{
		Type:         NotifyWelcome,
		Label:        "Sambutan murid baru",
		Description:  "Dikirim otomatis saat murid baru ditambahkan, bersama QR dan tautan halaman belajarnya.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: studentBasicTokens,
		SendsQR:      true,
		// Introduces the sender as Yani, the assistant — NOT as the instructor.
		// The old wording opened with "Saya {instruktur}", which claimed a
		// personal message from a named member of staff who had not written it
		// and would not see the reply. Naming the automation is both honest and
		// clearer: a student who knows they are talking to an assistant asks
		// about schedules and quota here, and saves the personal questions for
		// their actual instructor.
		Default: `Selamat datang di YPA Handayani Kendari, {nama}!
Anda terdaftar di kursus {kursus}.

Saya Yani, asisten AI dari YPA Handayani. Lewat nomor ini, saya akan:
• mengingatkan jadwal kelas Anda sebelum sesi dimulai
• mengirim materi dan catatan dari instruktur
• mengabarkan sisa kuota belajar Anda
• meminta penilaian Anda setelah setiap sesi

Instruktur pendamping Anda: {instruktur}.

Simpan QR di atas, lalu tunjukkan ke instruktur setiap kali sesi dimulai. Halaman belajar Anda:
{link}

Ada pertanyaan soal jadwal, materi, atau kuota? Kirim pesan di chat ini kapan saja. Saya dan tim YPA Handayani akan membantu menjawab.

Semoga lancar belajarnya. 🙏`,
	},
	{
		Type:         NotifyStudentLink,
		Label:        "Kirim ulang tautan",
		Description:  "Dikirim saat admin mengirim ulang tautan halaman murid.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: studentBasicTokens,
		SendsQR:      true,
		Default: `Halo {nama}, ini halaman belajar Anda di YPA Handayani:
{link}

Tunjukkan QR di atas ke instruktur setiap kali sesi dimulai. Simpan tangkapan layarnya supaya tetap bisa dipakai tanpa internet.`,
	},
	{
		Type:               NotifySessionReminder,
		Label:              "Pengingat sesi",
		Description:        "Dikirim sebelum kelas dimulai, sesuai jeda waktu di bawah.",
		Audience:           AudienceStudent,
		Trigger:            TriggerSchedule,
		Placeholders:       studentSessionTokens,
		UsesLeadTime:       true,
		DefaultLeadMinutes: 120,
		Default: `Halo {nama}, kami ingatkan jadwal kelas Anda hari {tanggal} pukul {jam} bersama {instruktur}.
Materi: {materi}
Sampai jumpa!`,
	},
	{
		Type:         NotifySessionStarted,
		Label:        "Konfirmasi sesi dimulai",
		Description:  "Dikirim ke murid begitu instruktur membuka sesi, sebagai bukti kehadiran.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: studentSessionTokens,
		Default: `Sesi Anda sudah dimulai — pertemuan ke-{pertemuan} bersama {instruktur}.
Materi hari ini: {materi}`,
	},
	{
		Type:         NotifySessionDone,
		Label:        "Ringkasan sesi selesai",
		Description:  "Dikirim ke murid setelah sesi ditutup, berisi durasi dan sisa kuota.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: studentSessionTokens,
		Default: `Terima kasih, {nama}. Pertemuan ke-{pertemuan} sudah selesai.
Sisa kuota Anda: {sisa_kuota} {satuan_kuota}.`,
	},
	{
		Type:         NotifyFeedbackRequest,
		Label:        "Permintaan penilaian",
		Description:  "Mengajak murid memberi nilai 1 sampai 5 dan komentar setelah sesi selesai.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: append([]string{"{link}"}, studentSessionTokens...),
		Default: `Bagaimana pertemuan ke-{pertemuan} tadi, {nama}?
Beri penilaian dan masukan Anda di halaman belajar:
{link}

Masukan Anda membantu kami memperbaiki layanan.`,
	},
	{
		Type:         NotifyFeedbackReceived,
		Label:        "Info penilaian untuk instruktur",
		Description:  "Memberi tahu instruktur saat muridnya mengirim penilaian.",
		Audience:     AudienceInstructor,
		Trigger:      TriggerEvent,
		Placeholders: []string{"{instruktur}", "{murid}", "{rating}", "{komentar}", "{pertemuan}"},
		Default: `Halo {instruktur}, {murid} memberi nilai {rating} dari 5 untuk pertemuan ke-{pertemuan}.
Komentar: {komentar}`,
	},
	{
		Type:         NotifyQuotaLow,
		Label:        "Kuota hampir habis",
		Description:  "Dikirim ke murid saat sisa kuotanya mencapai batas yang diatur di bawah.",
		Audience:     AudienceStudent,
		Trigger:      TriggerEvent,
		Placeholders: studentSessionTokens,
		// Reuses the lead-time field as an hours threshold; labelled for that
		// in the UI so the number never reads as minutes.
		UsesLeadTime:       true,
		DefaultLeadMinutes: 4,
		Default: `Halo {nama}, sisa kuota belajar Anda tinggal {sisa_kuota} {satuan_kuota}.
Jika ingin terus belajar setelah kuota habis, hubungi kantor YPA Handayani untuk menambah kuota.`,
	},
	{
		Type:               NotifyDailySchedule,
		Label:              "Jadwal harian instruktur",
		Description:        "Ringkasan jadwal mengajar hari ini, dikirim setiap pagi ke instruktur.",
		Audience:           AudienceInstructor,
		Trigger:            TriggerSchedule,
		Placeholders:       []string{"{instruktur}", "{tanggal}", "{jumlah_murid}", "{jadwal}"},
		UsesLeadTime:       true,
		DefaultLeadMinutes: 6 * 60, // 06:00, as minutes past midnight
		Default: `Selamat pagi, {instruktur}. Jadwal mengajar Anda hari {tanggal}: {jumlah_murid} murid.
{jadwal}`,
	},
}

// Notification type keys. Constants so a sender and the catalogue cannot drift
// apart via a typo, and so the message-log context matches the type exactly.
const (
	NotifyLeadWelcome      = "lead_welcome"
	NotifyWelcome          = "welcome"
	NotifyStudentLink      = "student_link"
	NotifySessionReminder  = "session_reminder"
	NotifySessionStarted   = "session_started"
	NotifySessionDone      = "session_done"
	NotifyFeedbackRequest  = "feedback_request"
	NotifyFeedbackReceived = "feedback_received"
	NotifyQuotaLow         = "quota_low"
	NotifyDailySchedule    = "daily_schedule"
)

// minutesPerDay bounds the daily schedule's send time (minutes past midnight).
const minutesPerDay = 24 * 60

// kindByType indexes the catalogue for lookup by the senders.
var kindByType = func() map[string]NotificationKind {
	m := make(map[string]NotificationKind, len(NotificationCatalog))
	for _, k := range NotificationCatalog {
		m[k.Type] = k
	}
	return m
}()

// NotificationSetting is a catalogue entry merged with its stored overrides —
// what the settings screen renders and what the senders read.
type NotificationSetting struct {
	NotificationKind
	Enabled         bool   `json:"enabled"`
	TemplateText    string `json:"templateText"`
	LeadTimeMinutes int    `json:"leadTimeMinutes"`
}

// loadNotificationSettings merges every catalogue entry with its stored row.
//
// One query, not one per type. A failed read is returned: answered with the
// catalogue alone, the screen showed every kind switched off with the
// shipped wording, as if the manager's settings and templates were gone.
func loadNotificationSettings() (map[string]NotificationSetting, error) {
	rows := make([]models.NotificationSchedule, 0, len(NotificationCatalog))
	if err := database.DB.Find(&rows).Error; err != nil {
		return nil, err
	}
	stored := make(map[string]models.NotificationSchedule, len(rows))
	for _, r := range rows {
		stored[r.NotificationType] = r
	}

	out := make(map[string]NotificationSetting, len(NotificationCatalog))
	for _, k := range NotificationCatalog {
		s := NotificationSetting{
			NotificationKind: k,
			TemplateText:     k.Default,
			LeadTimeMinutes:  k.DefaultLeadMinutes,
			// Off until a manager turns it on. Nothing starts messaging real
			// people the moment this ships.
			Enabled: false,
		}
		if r, ok := stored[k.Type]; ok {
			s.Enabled = r.Enabled
			s.LeadTimeMinutes = r.LeadTimeMinutes
			if strings.TrimSpace(r.TemplateText) != "" {
				s.TemplateText = r.TemplateText
			}
		}
		out[k.Type] = s
	}
	return out, nil
}

const notificationsReadFailedText = "Pengaturan notifikasi belum bisa dimuat. Coba muat ulang halaman."

// notificationSetting returns one merged setting.
func notificationSetting(notifyType string) (NotificationSetting, bool) {
	k, ok := kindByType[notifyType]
	if !ok {
		return NotificationSetting{}, false
	}
	s := NotificationSetting{NotificationKind: k, TemplateText: k.Default, LeadTimeMinutes: k.DefaultLeadMinutes}
	var row models.NotificationSchedule
	if err := database.DB.Where("notification_type = ?", notifyType).First(&row).Error; err == nil {
		s.Enabled = row.Enabled
		s.LeadTimeMinutes = row.LeadTimeMinutes
		if strings.TrimSpace(row.TemplateText) != "" {
			s.TemplateText = row.TemplateText
		}
	}
	return s, true
}

// ==================== HANDLERS ====================

// ListNotifications returns the catalogue merged with stored settings, in
// catalogue order.
func ListNotifications(c *gin.Context) {
	merged, err := loadNotificationSettings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": notificationsReadFailedText})
		return
	}
	out := make([]NotificationSetting, 0, len(NotificationCatalog))
	for _, k := range NotificationCatalog {
		out = append(out, merged[k.Type])
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

type notificationUpdateInput struct {
	Enabled         *bool   `json:"enabled"`
	TemplateText    *string `json:"templateText"`
	LeadTimeMinutes *int    `json:"leadTimeMinutes"`
}

// maxTemplateRunes bounds a notification template; the settings screen's
// textarea carries the same maxlength.
const maxTemplateRunes = 4000

// UpdateNotification saves the editable parts of one catalogue entry.
func UpdateNotification(c *gin.Context) {
	notifyType := c.Param("type")
	kind, ok := kindByType[notifyType]
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Jenis notifikasi ini tidak kami kenali. Muat ulang halaman, lalu coba lagi."})
		return
	}

	var in notificationUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": requestUnreadableText})
		return
	}

	var row models.NotificationSchedule
	if err := database.DB.Where("notification_type = ?", notifyType).First(&row).Error; err != nil {
		row = models.NotificationSchedule{
			NotificationType: notifyType,
			TemplateText:     kind.Default,
			LeadTimeMinutes:  kind.DefaultLeadMinutes,
		}
	}

	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if in.LeadTimeMinutes != nil {
		if *in.LeadTimeMinutes < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jeda waktu tidak boleh kurang dari 0."})
			return
		}
		// For the daily schedule the number is a time of day, in minutes past
		// midnight. 1440 or more never matches the dispatcher's clock, so the
		// schedule would silently never go out.
		if notifyType == NotifyDailySchedule && *in.LeadTimeMinutes >= minutesPerDay {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Jam kirim harus antara 00.00 dan 23.59."})
			return
		}
		row.LeadTimeMinutes = *in.LeadTimeMinutes
	}
	if in.TemplateText != nil {
		text := strings.TrimSpace(*in.TemplateText)
		// One WhatsApp message, not a document: the column is unbounded text,
		// and every send to every recipient carries it.
		if utf8.RuneCountInString(text) > maxTemplateRunes {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Teks notifikasi paling banyak 4.000 karakter. Persingkat teksnya, lalu simpan lagi."})
			return
		}
		// A blank save restores the shipped wording rather than silently
		// sending an empty WhatsApp.
		if text == "" {
			text = kind.Default
		}
		if msg := validateTemplate(kind, text); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		row.TemplateText = text
	}

	// Only the fields this request sent. A full-row Save wrote back every
	// column as read above: two managers editing one kind at once (one
	// switching it on, one fixing the wording) lost one change, and the
	// dispatcher's last_sent_date could be rewound, re-sending the day.
	var err error
	if row.ID == 0 {
		err = database.DB.Omit("last_sent_date").Create(&row).Error
	} else {
		updates := map[string]interface{}{}
		if in.Enabled != nil {
			updates["enabled"] = row.Enabled
		}
		if in.LeadTimeMinutes != nil {
			updates["lead_time_minutes"] = row.LeadTimeMinutes
		}
		if in.TemplateText != nil {
			updates["template_text"] = row.TemplateText
		}
		if len(updates) > 0 {
			err = database.DB.Model(&models.NotificationSchedule{}).Where("id = ?", row.ID).Updates(updates).Error
		}
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Notifikasi belum tersimpan. Coba lagi."})
		return
	}

	s, _ := notificationSetting(notifyType)
	c.JSON(http.StatusOK, gin.H{"message": "Notifikasi sudah disimpan.", "data": s})
}

// validateTemplate rejects a template that uses a token this kind cannot
// substitute, returning an Indonesian message. Catching it at save time beats
// discovering a literal "{murid}" in a message a student already received.
func validateTemplate(kind NotificationKind, text string) string {
	allowed := make(map[string]bool, len(kind.Placeholders))
	for _, p := range kind.Placeholders {
		allowed[p] = true
	}
	var unknown []string
	for _, tok := range templateTokens(text) {
		if !allowed[tok] {
			unknown = append(unknown, tok)
		}
	}
	if len(unknown) == 0 {
		return ""
	}
	sort.Strings(unknown)
	return "Placeholder ini tidak tersedia untuk notifikasi ini: " + strings.Join(unknown, ", ") +
		". Gunakan placeholder yang tercantum di atas kolom teks."
}

// templateTokens extracts every {token} in the text, deduplicated.
func templateTokens(text string) []string {
	seen := map[string]bool{}
	var out []string
	for {
		open := strings.IndexByte(text, '{')
		if open < 0 {
			return out
		}
		text = text[open:]
		close := strings.IndexByte(text, '}')
		if close < 0 {
			return out
		}
		tok := text[:close+1]
		// A brace with a space or a nested brace is prose, not a token. Step
		// past just that brace, not past the closing one: in "{nama {murid}"
		// the real token sits inside the span, and jumping over it left it
		// unchecked, so a token this kind cannot fill was saved and went out
		// as a literal "{murid}".
		if strings.ContainsAny(tok[1:close], "{ \n") {
			text = text[1:]
			continue
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
		text = text[close+1:]
	}
}
