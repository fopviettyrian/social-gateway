package main

import (
	"log"
	"time"

	"custom-backend/configs"
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/pkg/utils"

	"github.com/joho/godotenv"
)

func main() {
	log.Println("🔧 Creating new user: trantienphuc@gmail.com...")

	// Load .env file
	if err := godotenv.Load(); err != nil {
		log.Printf("⚠️  Warning: .env file not found: %v", err)
	}

	// Load configuration
	cfg := configs.LoadConfig()
	log.Println("✅ Configuration loaded")

	// Connect to database
	db, err := database.Connect(&cfg.Database)
	if err != nil {
		log.Fatalf("❌ Failed to connect to database: %v", err)
	}
	defer db.Close()
	log.Println("✅ Database connected")

	// Hash password
	hashedPassword, err := utils.HashPassword("123456789")
	if err != nil {
		log.Fatalf("❌ Failed to hash password: %v", err)
	}

	// Prepare user data
	email := "trantienphuc@gmail.com"
	username := "trantienphuc"
	displayName := "Tran Tien Phuc"

	// Check if user exists (by email OR username)
	var existingUser models.User
	result := db.DB.Where("email = ? OR username = ?", email, username).First(&existingUser)

	if result.Error == nil {
		// User exists - update password and verification status
		log.Printf("👤 User exists, updating password and verification status...")
		
		existingUser.Email = email
		existingUser.Username = username
		existingUser.Password = hashedPassword
		existingUser.IsEmailVerified = true
		existingUser.EmailVerifiedAt = &[]time.Time{time.Now()}[0]
		existingUser.Role = "user"
		existingUser.DisplayName = displayName
		
		if err := db.DB.Save(&existingUser).Error; err != nil {
			log.Fatalf("❌ Failed to update user: %v", err)
		}
		
		log.Printf("✅ User UPDATED: %s / 123456789", email)
	} else {
		// User doesn't exist - create new
		log.Printf("👤 Creating new user...")
		
		now := time.Now()
		newUser := models.User{
			Email:            email,
			Username:         username,
			Password:         hashedPassword,
			DisplayName:      displayName,
			FirstName:        "Tien Phuc",
			LastName:         "Tran",
			Role:             "user",
			IsEmailVerified:  true,
			EmailVerifiedAt:  &now,
			AvatarURL:        "https://d1xltpuqw8istm.cloudfront.net/defaults/default-avatar.png",
			HeaderURL:        "https://d1xltpuqw8istm.cloudfront.net/defaults/default-banner.jpg",
			FollowersCount:   0,
			FollowingCount:   0,
			PostsCount:       0,
			PrivateAccount:   false,
			AllowComments:    true,
			IsProfilePrivate: false,
		}

		if err := db.DB.Create(&newUser).Error; err != nil {
			log.Fatalf("❌ Failed to create user: %v", err)
		}

		log.Printf("✅ User CREATED: %s / 123456789", email)
	}

	log.Println("")
	log.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Println("📋 LOGIN CREDENTIALS:")
	log.Println("   Email:    trantienphuc@gmail.com")
	log.Println("   Username: trantienphuc")
	log.Println("   Password: 123456789")
	log.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}
