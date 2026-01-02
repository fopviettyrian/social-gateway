package main

import (
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// User struct - minimal fields needed for repair
type User struct {
	ID            string `gorm:"column:id;type:uuid;primaryKey"`
	Email         string `gorm:"column:email"`
	TOTPEnabled   bool   `gorm:"column:totp_enabled"`
	Is2FAEnabled  bool   `gorm:"column:is_2fa_enabled"`
	TOTPSecret    string `gorm:"column:totp_secret"`
}

func main() {
	// Load environment variables
	if err := godotenv.Load("../.env"); err != nil {
		log.Printf("Warning: .env file not found, using environment variables")
	}

	// Connect to database
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL not set in environment")
	}

	db, err := gorm.Open(postgres.Open(dbURL), &gorm.Config{})
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}

	log.Println("=== TOTP/2FA FIELD SYNCHRONIZATION REPAIR ===")
	log.Println("")

	// Find users where totp_enabled != is_2fa_enabled
	var mismatchedUsers []User
	if err := db.Table("users").
		Where("totp_enabled != is_2fa_enabled").
		Find(&mismatchedUsers).Error; err != nil {
		log.Fatal("Failed to query users:", err)
	}

	if len(mismatchedUsers) == 0 {
		log.Println("✅ No mismatched users found. All users are in sync!")
		return
	}

	log.Printf("⚠️  Found %d users with mismatched totp_enabled/is_2fa_enabled fields\n", len(mismatchedUsers))
	log.Println("")

	// Display users needing repair
	log.Println("Users to be repaired:")
	for i, user := range mismatchedUsers {
		secretState := "NULL"
		if user.TOTPSecret != "" {
			secretState = "HAS_SECRET"
		}
		log.Printf("%d. Email: %s | totp_enabled=%v | is_2fa_enabled=%v | secret=%s",
			i+1, user.Email, user.TOTPEnabled, user.Is2FAEnabled, secretState)
	}
	log.Println("")

	// Confirm before proceeding
	log.Print("Do you want to proceed with repair? (yes/no): ")
	var confirm string
	fmt.Scanln(&confirm)

	if confirm != "yes" {
		log.Println("Repair cancelled.")
		return
	}

	log.Println("")
	log.Println("Starting repair...")
	log.Println("")

	// Repair strategy:
	// - If totp_enabled=true → set is_2fa_enabled=true (user has TOTP)
	// - If totp_enabled=false → set is_2fa_enabled=false (user doesn't have TOTP)
	// totp_enabled is the source of truth (it's what the code actually checks)

	repairedCount := 0
	for _, user := range mismatchedUsers {
		// Sync is_2fa_enabled to match totp_enabled
		updates := map[string]interface{}{
			"is_2fa_enabled": user.TOTPEnabled,
		}

		if err := db.Table("users").Where("id = ?", user.ID).Updates(updates).Error; err != nil {
			log.Printf("❌ Failed to repair user %s: %v", user.Email, err)
			continue
		}

		log.Printf("✅ Repaired user %s: is_2fa_enabled set to %v (to match totp_enabled)",
			user.Email, user.TOTPEnabled)
		repairedCount++
	}

	log.Println("")
	log.Printf("=== REPAIR COMPLETE: %d/%d users synchronized ===", repairedCount, len(mismatchedUsers))
	log.Println("")
	log.Println("Summary:")
	log.Printf("- Total mismatched users found: %d", len(mismatchedUsers))
	log.Printf("- Successfully repaired: %d", repairedCount)
	log.Printf("- Failed: %d", len(mismatchedUsers)-repairedCount)
	log.Println("")
	log.Println("Note: From now on, EnableTOTP/DisableTOTP will keep both fields in sync automatically.")
}
