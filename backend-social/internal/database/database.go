package database

import (
	"fmt"
	"log"

	"custom-backend/configs"
	"custom-backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Database struct {
	DB *gorm.DB
}

// Connect initializes database connection
func Connect(config *configs.DatabaseConfig) (*Database, error) {
	dsn := config.DSN()

	// Configure GORM logger
	logLevel := logger.Info
	if config.SSLMode == "disable" {
		logLevel = logger.Silent
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logLevel),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	log.Println("✅ Database connected successfully")

	return &Database{DB: db}, nil
}

// AutoMigrate runs all database migrations
func (d *Database) AutoMigrate() error {
	log.Println("🔄 Running database migrations...")

	// Run GORM AutoMigrate for models
	err := d.DB.AutoMigrate(
		&models.User{},
		&models.UserOAuthIdentity{},
		&models.Post{},
		&models.Follow{},
		&models.Like{},
		&models.Retweet{},
		&models.Bookmark{},
		&models.Notification{},
		&models.Media{},
		&models.Session{},
		&models.Subscription{},
		&models.Purchase{},
		&models.News{},
		&models.VerificationCode{},
		&models.ReferralCode{},
		&models.ReferralInvitation{},
		&models.ReferralReward{},
		&models.PaymentMethod{}, // ✅ Added for automatic payment_methods table creation
	)

	if err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	// Apply custom SQL migrations that GORM might miss
	log.Println("🔧 Applying custom SQL migrations...")

	// Migration 017: OAuth fields (GORM sometimes doesn't add new columns to existing tables)
	d.DB.Exec("ALTER TABLE users ADD COLUMN IF NOT EXISTS oauth_provider VARCHAR(50)")
	d.DB.Exec("ALTER TABLE users ADD COLUMN IF NOT EXISTS oauth_provider_id VARCHAR(255)")
	d.DB.Exec("CREATE INDEX IF NOT EXISTS idx_users_oauth_provider ON users(oauth_provider, oauth_provider_id)")
	d.DB.Exec("ALTER TABLE users ALTER COLUMN password DROP NOT NULL")

	// Migration 044: Add bookmark_count column to posts table
	d.DB.Exec("ALTER TABLE posts ADD COLUMN IF NOT EXISTS bookmark_count INT DEFAULT 0")

	// Migration 046: Add title column to posts table
	d.DB.Exec("ALTER TABLE posts ADD COLUMN IF NOT EXISTS title VARCHAR(500)")
	d.DB.Exec("CREATE INDEX IF NOT EXISTS idx_posts_bookmark_count ON posts(bookmark_count)")
	d.DB.Exec(`
		UPDATE posts p 
		SET bookmark_count = (
			SELECT COUNT(*) 
			FROM bookmarks b 
			WHERE b.post_id = p.id
		)
		WHERE EXISTS (
			SELECT 1 
			FROM bookmarks b 
			WHERE b.post_id = p.id
		)
	`)

	// Migration 045: Sessions table tracking fields (from thai_dec24_v1)
	log.Println("🔧 Ensuring sessions table has all required tracking columns...")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_active_at TIMESTAMP")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS country VARCHAR(100)")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS country_code VARCHAR(2)")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS city VARCHAR(100)")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS region VARCHAR(100)")
	d.DB.Exec("ALTER TABLE sessions ADD COLUMN IF NOT EXISTS timezone VARCHAR(50)")

	// Set admin role for specific email (for testing/development)
	adminEmail := "kyvaldov@gmail.com"
	result := d.DB.Exec("UPDATE users SET role = 'admin' WHERE email = ?", adminEmail)
	if result.RowsAffected > 0 {
		log.Printf("✅ Admin role set for %s", adminEmail)
	}

	log.Println("✅ Migrations completed successfully")
	return nil
}

// Close closes the database connection
func (d *Database) Close() error {
	sqlDB, err := d.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// Ping checks if database is accessible
func (d *Database) Ping() error {
	sqlDB, err := d.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Ping()
}
