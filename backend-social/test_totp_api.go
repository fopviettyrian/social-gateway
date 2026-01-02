package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

func main() {
	// Load .env
	godotenv.Load("../.env.production")
	
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL not set")
	}
	
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatal("Connection error:", err)
	}
	defer db.Close()
	
	email := "Phuoctai.1810@gmail.com"
	
	var userID, username, totpSecret string
	var totpEnabled bool
	
	query := `SELECT id, username, totp_enabled, COALESCE(totp_secret, '') FROM users WHERE email = $1`
	err = db.QueryRow(query, email).Scan(&userID, &username, &totpEnabled, &totpSecret)
	
	if err != nil {
		log.Fatal("Query error:", err)
	}
	
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("📊 DATABASE QUERY RESULT")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("Email: %s\n", email)
	fmt.Printf("User ID: %s\n", userID)
	fmt.Printf("Username: %s\n", username)
	fmt.Printf("TOTP Enabled: %v\n", totpEnabled)
	if totpSecret == "" {
		fmt.Println("TOTP Secret: NULL")
	} else {
		fmt.Println("TOTP Secret: HAS_SECRET")
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()
	fmt.Println("✅ API Response should be:")
	fmt.Printf(`{"enabled": %v, "has_backup_codes": false}`, totpEnabled)
	fmt.Println()
}
