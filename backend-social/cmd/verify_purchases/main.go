package main

import (
	"custom-backend/configs"
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"fmt"
	"log"
	
	"github.com/google/uuid"
)

func main() {
	fmt.Println("╔════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║     VERIFY MARKETPLACE PURCHASE HISTORY - DATABASE CHECK          ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════════╝")
	fmt.Println()
	
	cfg := configs.LoadConfig()
	db, err := database.Connect(&cfg.Database)
	if err != nil {
		log.Fatalf("❌ DB connection failed: %v", err)
	}
	
	fmt.Printf("✅ Connected to database: %s\n", cfg.Database.DBName)
	fmt.Println()
	
	userID := uuid.MustParse("0647e41a-821e-49e0-aa36-ba7c1c96fbbe")
	
	// Count orders
	var orderCount int64
	db.DB.Model(&models.MarketplaceOrder{}).
		Where("user_id = ?", userID).
		Count(&orderCount)
	
	fmt.Printf("✅ Total orders in DB: %d\n", orderCount)
	
	// Count order items
	var itemCount int64
	db.DB.Table("marketplace_order_items").
		Joins("JOIN marketplace_orders ON marketplace_orders.id = marketplace_order_items.order_id").
		Where("marketplace_orders.user_id = ?", userID).
		Count(&itemCount)
	
	fmt.Printf("✅ Total order items in DB: %d\n", itemCount)
	fmt.Println()
	
	// Show recent orders with items
	var orders []models.MarketplaceOrder
	db.DB.Where("user_id = ?", userID).
		Order("created_at DESC").
		Limit(5).
		Find(&orders)
	
	fmt.Println("📦 Recent orders with items:")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	for i, order := range orders {
		// Load items for this order
		var items []models.MarketplaceOrderItem
		db.DB.Where("order_id = ?", order.ID).Find(&items)
		
		fmt.Printf("\n%d. Order: %s\n", i+1, order.OrderNumber)
		fmt.Printf("   Total: $%.2f\n", float64(order.Total)/100)
		fmt.Printf("   Payment: %s | Order: %s\n", order.PaymentStatus, order.OrderStatus)
		fmt.Printf("   Date: %s\n", order.CreatedAt.Format("2006-01-02 15:04:05"))
		fmt.Printf("   Stripe PI: %s\n", *order.StripePaymentIntentID)
		fmt.Printf("   Items (%d):\n", len(items))
		for j, item := range items {
			fmt.Printf("      %d. %s\n", j+1, item.ProductName)
			fmt.Printf("         Quantity: %d × $%.2f = $%.2f\n", 
				item.Quantity, 
				float64(item.Price)/100,
				float64(item.Subtotal)/100)
		}
	}
	
	fmt.Println()
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	
	if orderCount == 0 {
		fmt.Println("❌ NO ORDERS FOUND - Purchase history will show 'No Purchases Yet'")
		fmt.Println()
		fmt.Println("Run: ./scripts/test_finalize_e2e.sh")
		fmt.Println("To create a test order")
	} else {
		fmt.Println("✅ Orders found in database!")
		fmt.Println("✅ Purchase history should display in UI:")
		fmt.Println("   Settings → Chợ giao dịch → Mua hàng")
		fmt.Println()
		fmt.Println("If UI still shows 'No Purchases Yet':")
		fmt.Println("   1. Check API: GET /api/payments/marketplace-purchases")
		fmt.Println("   2. Clear browser cache (Ctrl+Shift+R)")
		fmt.Println("   3. Check browser console for errors")
	}
	
	fmt.Println()
	fmt.Println("╔════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║                     ✅ VERIFICATION COMPLETE                        ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════════╝")
}
