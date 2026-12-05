package database

import (
	"fmt"
	"log"
	"os"
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/plugin/opentelemetry/tracing"
)

var DB *gorm.DB

// TimeZone is the zone the database session runs in. Every SQL date function
// (and the one-clock-in-per-day index) reads wall-clock days in it, so it must
// match the process TZ the gateway's own day boundaries use: Kendari is WITA.
const TimeZone = "Asia/Makassar"

// openDB and fatalf are Connect's two side effects that leave the process:
// dialling Postgres and exiting. Variables only so a test can exercise
// Connect's DSN assembly on sqlite, and observe the fatal path.
var (
	openDB = func(dsn string) (*gorm.DB, error) { return gorm.Open(postgres.Open(dsn), &gorm.Config{}) }
	fatalf = log.Fatalf
)

// envOr is the variable's value, or def when it is unset or empty.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// dsn assembles the connection string from DB_*; DATABASE_URL replaces it
// (the operator-generated URI, say), with TimeZone added when it has none.
// sslmode defaults to disable: in the cluster Postgres sits in the same
// namespace behind a NetworkPolicy, and locally it is a compose service.
func dsn() string {
	if custom := os.Getenv("DATABASE_URL"); custom != "" {
		return withTimeZone(custom)
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s TimeZone=%s",
		envOr("DB_HOST", "127.0.0.1"),
		envOr("DB_PORT", "5432"),
		envOr("DB_USER", "handayani"),
		envOr("DB_PASSWORD", "password"),
		envOr("DB_NAME", "handayani"),
		envOr("DB_SSLMODE", "disable"),
		TimeZone,
	)
}

// withTimeZone adds the session TimeZone to a URL or keyword DSN that does not
// set one. Without it the session would run in the server's zone (UTC in the
// official image) and every DATE() in SQL would cut days eight hours off.
func withTimeZone(d string) string {
	if strings.Contains(d, "TimeZone=") || strings.Contains(d, "timezone=") {
		return d
	}
	if strings.HasPrefix(d, "postgres://") || strings.HasPrefix(d, "postgresql://") {
		sep := "?"
		if strings.Contains(d, "?") {
			sep = "&"
		}
		// Unescaped on purpose. gorm's postgres driver pulls the zone out of
		// the raw DSN with a regex and hands it, undecoded, to Postgres and to
		// time.LoadLocation. "Asia%2FMakassar" is rejected by both, so every
		// connection over a URL DSN (the cluster's DATABASE_URL) failed. A
		// slash is legal in a query string, and pgx's own parser reads it fine.
		return d + sep + "TimeZone=" + TimeZone
	}
	return d + " TimeZone=" + TimeZone
}

// Connect opens the shared database. It does not migrate: Migrate does, under
// a lock, so several gateway pods starting at once cannot race each other.
func Connect() {
	var err error
	DB, err = openDB(dsn())
	if err != nil {
		fatalf("Failed to connect to database: %v", err)
		return
	}
	log.Println("Database connection established")
}

// EnableTracing installs the GORM OpenTelemetry plugin without SQL query variables.
func EnableTracing() {
	if DB == nil {
		return
	}
	if err := DB.Use(tracing.NewPlugin(
		tracing.WithoutQueryVariables(),
		tracing.WithoutMetrics(),
	)); err != nil {
		log.Printf("WARNING: failed to register GORM OpenTelemetry plugin: %v", err)
	}
}
