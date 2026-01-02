package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type User struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

type Order struct {
	ID            string    `json:"id"`
	OrderNumber   string    `json:"order_number"`
	UserID        string    `json:"user_id"`
	PaymentStatus string    `json:"payment_status"`
	OrderStatus   string    `json:"order_status"`
	Total         int64     `json:"total"`
	CreatedAt     time.Time `json:"created_at"`
}

func main() {
	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║     MARKETPLACE PURCHASES DIAGNOSTIC TOOL                  ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Println()

	// Load .env from custom-backend directory
	godotenv.Load(".env")
	// Also try parent directory
	godotenv.Load("../.env")

	// Get credentials from environment
	email := os.Getenv("DIAG_EMAIL")
	password := os.Getenv("DIAG_PASSWORD")

	if email == "" || password == "" {
		fmt.Println("❌ Missing credentials")
		fmt.Println("\nUsage:")
		fmt.Println("  DIAG_EMAIL=\"your@email.com\" DIAG_PASSWORD=\"yourpass\" go run cmd/diagnose_purchases/main.go")
		fmt.Println("\nOR set in environment:")
		fmt.Println("  export DIAG_EMAIL=\"your@email.com\"")
		fmt.Println("  export DIAG_PASSWORD=\"yourpass\"")
		fmt.Println("  go run cmd/diagnose_purchases/main.go")
		fmt.Println("\n⚠️  Note: Do NOT commit credentials to git!")
		return
	}

	fmt.Printf("✅ Credentials loaded: %s\n\n", email)

	// 1. Login to get access token
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("STEP 1: LOGIN")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	client := &http.Client{}
	
	loginPayload := map[string]string{
		"email":    email,
		"password": password,
	}
	loginBody, _ := json.Marshal(loginPayload)
	
	loginReq, _ := http.NewRequest("POST", "http://localhost:8080/api/auth/login", bytes.NewBuffer(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")

	loginResp, err := client.Do(loginReq)
	if err != nil {
		log.Fatalf("❌ Login request failed: %v", err)
	}
	defer loginResp.Body.Close()

	if loginResp.StatusCode != 200 {
		body, _ := io.ReadAll(loginResp.Body)
		log.Fatalf("❌ Login failed (status %d): %s", loginResp.StatusCode, string(body))
	}

	var loginResult map[string]interface{}
	json.NewDecoder(loginResp.Body).Decode(&loginResult)

	accessToken, ok := loginResult["access_token"].(string)
	if !ok || accessToken == "" {
		log.Fatal("❌ No access_token in login response")
	}

	tokenPreview := accessToken
	if len(accessToken) > 15 {
		tokenPreview = accessToken[:15] + "..."
	}
	fmt.Printf("✅ Login successful\n")
	fmt.Printf("   Token: %s (length: %d)\n\n", tokenPreview, len(accessToken))

	// 2. Get current user
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("STEP 2: GET CURRENT USER")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	req, _ := http.NewRequest("GET", "http://localhost:8080/api/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("❌ Failed to get user: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		log.Fatalf("❌ API returned %d (token might be expired)", resp.StatusCode)
	}

	var user User
	json.NewDecoder(resp.Body).Decode(&user)

	fmt.Printf("✅ Current User:\n")
	fmt.Printf("   User ID:  %s\n", user.ID)
	fmt.Printf("   Email:    %s\n", user.Email)
	fmt.Printf("   Username: %s\n\n", user.Username)

	// 3. Connect to DB
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("STEP 3: CHECK DATABASE")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("❌ DATABASE_URL not set")
	}

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatalf("❌ Failed to connect to DB: %v", err)
	}
	defer db.Close()

	fmt.Println("✅ Connected to database\n")

	// Query orders for current user
	query := `
		SELECT id, order_number, user_id, payment_status, order_status, total, created_at
		FROM marketplace_orders
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT 10
	`

	rows, err := db.Query(query, user.ID)
	if err != nil {
		log.Fatalf("❌ DB query failed: %v", err)
	}
	defer rows.Close()

	var orders []Order
	for rows.Next() {
		var o Order
		err := rows.Scan(&o.ID, &o.OrderNumber, &o.UserID, &o.PaymentStatus, &o.OrderStatus, &o.Total, &o.CreatedAt)
		if err != nil {
			log.Printf("❌ Scan error: %v", err)
			continue
		}
		orders = append(orders, o)
	}

	fmt.Printf("📊 Orders found in DB: %d\n\n", len(orders))

	if len(orders) > 0 {
		fmt.Println("Orders:")
		for i, o := range orders {
			fmt.Printf("  %d. %s | $%.2f | %s | %s\n",
				i+1, o.OrderNumber, float64(o.Total)/100, o.PaymentStatus, o.CreatedAt.Format("2006-01-02 15:04"))
		}
		fmt.Println()
	}

	// 4. Check purchases API
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("STEP 4: CHECK PURCHASES API")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	req2, _ := http.NewRequest("GET", "http://localhost:8080/api/payments/marketplace-purchases", nil)
	req2.Header.Set("Authorization", "Bearer "+accessToken)

	resp2, err := client.Do(req2)
	if err != nil {
		log.Fatalf("❌ Failed to call API: %v", err)
	}
	defer resp2.Body.Close()

	var apiResult map[string]interface{}
	json.NewDecoder(resp2.Body).Decode(&apiResult)

	apiOrders := []interface{}{}
	if ordersArr, ok := apiResult["orders"].([]interface{}); ok {
		apiOrders = ordersArr
	}

	fmt.Printf("📊 Orders from API: %d\n", len(apiOrders))
	fmt.Printf("   Status Code: %d\n\n", resp2.StatusCode)

	// 4. Create test order if needed
	if len(orders) == 0 {
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Println("STEP 4: CREATE TEST ORDER")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		orderID := uuid.New()
		orderNumber := fmt.Sprintf("MP-TEST-%d", time.Now().Unix())
		itemID := uuid.New()
		productID := "test-product-" + uuid.New().String()[:8]

		// Insert order
		_, err = db.Exec(`
			INSERT INTO marketplace_orders 
			(id, user_id, order_number, subtotal, shipping_cost, tax, total, 
			 order_status, payment_status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		`, orderID, user.ID, orderNumber, 4999, 0, 0, 4999,
			"processing", "paid", time.Now(), time.Now())

		if err != nil {
			log.Fatalf("❌ Failed to create order: %v", err)
		}

		// Insert order item
		_, err = db.Exec(`
			INSERT INTO marketplace_order_items
			(id, order_id, product_id, product_name, quantity, price, subtotal, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, itemID, orderID, productID, "Test Product", 1, 4999, 4999, time.Now())

		if err != nil {
			log.Printf("⚠️  Failed to create order item: %v", err)
		}

		fmt.Printf("✅ Test order created:\n")
		fmt.Printf("   Order ID: %s\n", orderID)
		fmt.Printf("   Order Number: %s\n", orderNumber)
		fmt.Printf("   Amount: $49.99\n\n")

		// Re-query
		rows2, _ := db.Query(query, user.ID)
		ordersAfter := 0
		for rows2.Next() {
			ordersAfter++
		}
		rows2.Close()

		fmt.Printf("📊 Orders in DB after test: %d\n\n", ordersAfter)
	}

	// 5. Summary
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("SUMMARY")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	fmt.Printf("User ID:         %s\n", user.ID)
	fmt.Printf("Email:           %s\n", user.Email)
	fmt.Printf("DB Orders:       %d\n", len(orders))
	fmt.Printf("API Orders:      %d\n", len(apiOrders))

	if len(orders) > 0 && len(apiOrders) == 0 {
		fmt.Println("\n❌ BUG FOUND: DB has orders but API returns empty!")
		fmt.Println("   → Check GetMarketplacePurchases handler")
	} else if len(orders) == 0 {
		fmt.Println("\n✅ No orders yet (expected if no payments made)")
	} else if len(orders) == len(apiOrders) {
		fmt.Println("\n✅ API and DB match - working correctly!")
	}

	fmt.Println("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("Check UI at:")
	fmt.Println("  • /settings?tab=marketplace&marketplaceTab=purchases")
	fmt.Println("  • /settings?tab=profile&profileTab=billing")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}
