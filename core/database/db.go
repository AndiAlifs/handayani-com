package database

import (
	"fmt"
	"log"
	"os"

	"handayani-core/models"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

var DB *gorm.DB

// openDB and fatalf are Connect's two side effects that leave the process:
// dialling MySQL and exiting. Variables only so a test can exercise Connect's
// DSN assembly and migrate step on sqlite, and observe the fatal path.
var (
	openDB = func(dsn string) (*gorm.DB, error) { return gorm.Open(mysql.Open(dsn), &gorm.Config{}) }
	fatalf = log.Fatalf
)

func Connect() {
	// Get individual environment variables
	dbUser := os.Getenv("DB_USER")
	dbPassword := os.Getenv("DB_PASSWORD")
	dbHost := os.Getenv("DB_HOST")
	dbPort := os.Getenv("DB_PORT")
	dbName := os.Getenv("DB_NAME")

	// Set defaults for local development
	if dbUser == "" {
		dbUser = "root"
	}
	if dbPassword == "" {
		dbPassword = "password"
	}
	if dbHost == "" {
		dbHost = "127.0.0.1"
	}
	if dbPort == "" {
		dbPort = "3306"
	}
	if dbName == "" {
		dbName = "handayani"
	}

	// Construct DSN
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		dbUser, dbPassword, dbHost, dbPort, dbName)

	// Allow override with full MYSQL_DSN if provided
	if customDSN := os.Getenv("MYSQL_DSN"); customDSN != "" {
		dsn = customDSN
	}

	var err error
	DB, err = openDB(dsn)
	if err != nil {
		fatalf("Failed to connect to database: %v", err)
	}

	log.Println("Database connection established")

	// Auto Migrate
	err = DB.AutoMigrate(&models.User{}, &models.Attendance{}, &models.LeaveRequest{})
	if err != nil {
		log.Printf("Failed to migrate database: %v", err)
	}
}
