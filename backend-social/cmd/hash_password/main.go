package main

import (
	"fmt"
	"log"
	
	"golang.org/x/crypto/bcrypt"
)

func main() {
	password := "123456789"
	
	// Generate bcrypt hash with cost 12 (same as your app)
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		log.Fatalf("Failed to hash password: %v", err)
	}
	
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("🔑 Bcrypt Hash Generated")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("\nPassword: %s\n", password)
	fmt.Printf("Hash: %s\n\n", string(hashedPassword))
	
	fmt.Println("📋 SQL Command to create user:")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	
	sql := fmt.Sprintf(`
INSERT INTO users (
    id,
    email,
    username,
    password,
    display_name,
    first_name,
    last_name,
    role,
    is_email_verified,
    email_verified_at,
    avatar_url,
    header_url,
    followers_count,
    following_count,
    posts_count,
    private_account,
    allow_comments,
    is_profile_private,
    created_at,
    updated_at
) VALUES (
    gen_random_uuid(),
    'nguyenhoang@gmail.com',
    'nguyenhoang',
    '%s',
    'Nguyen Hoang',
    'Nguyen',
    'Hoang',
    'user',
    true,
    NOW(),
    'https://d1xltpuqw8istm.cloudfront.net/defaults/default-avatar.png',
    'https://d1xltpuqw8istm.cloudfront.net/defaults/default-banner.jpg',
    0,
    0,
    0,
    false,
    true,
    false,
    NOW(),
    NOW()
)
ON CONFLICT (email) DO UPDATE SET
    password = EXCLUDED.password,
    username = EXCLUDED.username,
    is_email_verified = true,
    email_verified_at = NOW(),
    updated_at = NOW();
`, string(hashedPassword))
	
	fmt.Println(sql)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("\n✅ Copy the SQL command above and run it in your database")
	fmt.Println("📧 Email: nguyenhoang@gmail.com")
	fmt.Println("🔑 Password: 123456789")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}
