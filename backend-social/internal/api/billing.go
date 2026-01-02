package api

import (
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"log"
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// BillingHandler handles billing and subscription operations
type BillingHandler struct {
	db *database.Database
}

// NewBillingHandler creates a new billing handler
func NewBillingHandler(db *database.Database) *BillingHandler {
	return &BillingHandler{
		db: db,
	}
}

// GetSubscription returns the user's active subscription
// GET /api/billing/subscription
func (h *BillingHandler) GetSubscription(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
	var subscription models.Subscription
	err := h.db.DB.Where("user_id = ? AND status = ?", userID, "active").
		Preload("Creator").
		First(&subscription).Error

	if err != nil {
		// No active subscription found
		return c.JSON(fiber.Map{
			"subscription": nil,
		})
	}

	// Format response
	response := fiber.Map{
		"id":                 subscription.ID,
		"creator_id":         subscription.CreatorID,
		"status":             subscription.Status,
		"current_period_end": subscription.CurrentPeriodEnd,
		"created_at":         subscription.CreatedAt,
	}

	if subscription.PriceCents != nil {
		response["price_cents"] = *subscription.PriceCents
	}

	if subscription.Creator.ID != uuid.Nil {
		response["creator"] = fiber.Map{
			"id":           subscription.Creator.ID,
			"username":     subscription.Creator.Username,
			"display_name": subscription.Creator.DisplayName,
			"avatar_url":   subscription.Creator.AvatarURL,
		}
	}

	return c.JSON(fiber.Map{
		"subscription": response,
	})
}

// GetInvoices returns the user's payment history
// GET /api/billing/invoices?limit=20
func (h *BillingHandler) GetInvoices(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Parse limit parameter
	limitStr := c.Query("limit", "20")
	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100 // Cap at 100
	}

	// Get post purchases (content purchases)
	var postPurchases []models.PostPurchase
	h.db.DB.Where("user_id = ?", userID).
		Preload("Post").
		Preload("Post.User").
		Order("purchased_at DESC").
		Limit(limit).
		Find(&postPurchases)

	// Get marketplace orders
	var marketplaceOrders []models.MarketplaceOrder
	h.db.DB.Where("user_id = ?", userID).
		Order("created_at DESC").
		Limit(limit).
		Find(&marketplaceOrders)

	// Convert to unified invoice format
	type Invoice struct {
		ID          string  `json:"id"`
		Type        string  `json:"type"`        // "post", "subscription", "marketplace"
		Amount      int64   `json:"amount"`      // in cents
		Currency    string  `json:"currency"`
		Status      string  `json:"status"`
		Description string  `json:"description"`
		Date        string  `json:"date"`
		PostID      *string `json:"post_id,omitempty"`
		OrderID     *string `json:"order_id,omitempty"`
	}

	invoices := make([]Invoice, 0)

	// Add post purchases
	for _, pp := range postPurchases {
		postIDStr := pp.PostID.String()
		description := "Post unlock"
		if pp.Post.ID != uuid.Nil && pp.Post.Content != "" {
			// Truncate content for description
			content := pp.Post.Content
			if len(content) > 50 {
				content = content[:50] + "..."
			}
			description = "Post: " + content
		}

		invoices = append(invoices, Invoice{
			ID:          pp.ID.String(),
			Type:        "post",
			Amount:      pp.AmountCents,
			Currency:    "usd",
			Status:      "paid",
			Description: description,
			Date:        pp.PurchasedAt.Format("2006-01-02T15:04:05Z07:00"),
			PostID:      &postIDStr,
		})
	}

	// Add marketplace orders
	for _, order := range marketplaceOrders {
		orderIDStr := order.ID.String()
		description := "Marketplace order #" + order.OrderNumber

		invoices = append(invoices, Invoice{
			ID:          order.ID.String(),
			Type:        "marketplace",
			Amount:      order.Total,
			Currency:    "usd",
			Status:      string(order.PaymentStatus),
			Description: description,
			Date:        order.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			OrderID:     &orderIDStr,
		})
	}

	// Sort by date (most recent first) - simple bubble sort for small arrays
	for i := 0; i < len(invoices); i++ {
		for j := i + 1; j < len(invoices); j++ {
			if invoices[i].Date < invoices[j].Date {
				invoices[i], invoices[j] = invoices[j], invoices[i]
			}
		}
	}

	// Apply limit
	if len(invoices) > limit {
		invoices = invoices[:limit]
	}

	return c.JSON(fiber.Map{
		"invoices": invoices,
		"total":    len(invoices),
	})
}

// CreatePortalSession creates a Stripe Customer Portal session
// POST /api/billing/portal-session
func (h *BillingHandler) CreatePortalSession(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user to check Stripe customer ID
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		log.Printf("[CreatePortalSession] Failed to get user: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// Check if user has Stripe customer ID
	if user.StripeCustomerID == nil || *user.StripeCustomerID == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "No payment methods found. Please add a payment method first.",
		})
	}

	// TODO: In a full implementation, you would create a Stripe Customer Portal session here
	// For now, return a placeholder response
	// 
	// Example implementation:
	// params := &stripe.BillingPortalSessionParams{
	//     Customer:  stripe.String(*user.StripeCustomerID),
	//     ReturnURL: stripe.String(os.Getenv("FRONTEND_URL") + "/settings/billing"),
	// }
	// session, err := billingportalsession.New(params)
	// if err != nil {
	//     return c.Status(500).JSON(fiber.Map{"error": "Failed to create portal session"})
	// }
	// return c.JSON(fiber.Map{"url": session.URL})

	return c.Status(501).JSON(fiber.Map{
		"error": "Stripe Customer Portal not implemented yet. Please manage subscriptions through the app.",
	})
}
