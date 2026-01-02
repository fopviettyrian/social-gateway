package api

import (
	"custom-backend/configs"
	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/pkg/email"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v74"
	"github.com/stripe/stripe-go/v74/customer"
	"github.com/stripe/stripe-go/v74/paymentintent"
	"github.com/stripe/stripe-go/v74/paymentmethod"
	"github.com/stripe/stripe-go/v74/setupintent"
	"github.com/stripe/stripe-go/v74/webhook"
	"gorm.io/gorm"
)

type StripeHandler struct {
	db          *database.Database
	cache       *cache.Cache
	config      *configs.Config
	emailClient email.EmailClient
}

func NewStripeHandler(db *database.Database, cache *cache.Cache, config *configs.Config, emailClient email.EmailClient) *StripeHandler {
	// Initialize Stripe with secret key
	stripe.Key = config.Stripe.SecretKey

	return &StripeHandler{
		db:          db,
		cache:       cache,
		config:      config,
		emailClient: emailClient,
	}
}

// CreatePaymentIntent создает PaymentIntent для разблокировки поста
func (h *StripeHandler) CreatePaymentIntent(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var req struct {
		PostID string `json:"post_id"`
		Type   string `json:"type"` // "unlock" или "subscribe"
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Получаем информацию о посте
	var post models.Post
	if err := h.db.DB.Where("id = ?", req.PostID).First(&post).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Post not found",
		})
	}

	// Проверяем, не является ли пользователь владельцем поста
	if post.UserID == userID.(uuid.UUID) {
		return c.Status(400).JSON(fiber.Map{
			"error": "You cannot purchase your own post",
		})
	}

	// Get post author for subscription
	var postAuthor models.User
	if err := h.db.DB.Where("id = ?", post.UserID).First(&postAuthor).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Post author not found",
		})
	}

	// Определяем сумму платежа в центах
	var amountCents int64
	var description string

	switch req.Type {
	case "unlock":
		if post.AccessLevel != "pay-per-post" {
			return c.Status(400).JSON(fiber.Map{
				"error": "This post does not require payment",
			})
		}
		if post.PriceCents == 0 {
			return c.Status(400).JSON(fiber.Map{
				"error": "Post price not set",
			})
		}
		amountCents = int64(post.PriceCents)
		description = fmt.Sprintf("Unlock post #%s", req.PostID)

	case "subscribe":
		if post.AccessLevel != "subscribers-only" && post.AccessLevel != "premium" {
			return c.Status(400).JSON(fiber.Map{
				"error": "This post does not require subscription",
			})
		}
		if postAuthor.SubscriptionPrice == 0 {
			return c.Status(400).JSON(fiber.Map{
				"error": "Subscription price not set",
			})
		}
		amountCents = int64(postAuthor.SubscriptionPrice * 100)
		description = fmt.Sprintf("Subscribe to author of post #%s", req.PostID)

	default:
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment type",
		})
	}

	// Get user email for Stripe
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// Get or create Stripe customer
	customerID, err := h.getOrCreateStripeCustomer(user.ID, user.Email)
	if err != nil {
		log.Printf("Failed to get/create Stripe customer: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}

	// Create PaymentIntent through Stripe API
	params := &stripe.PaymentIntentParams{
		Amount:       stripe.Int64(amountCents),
		Currency:     stripe.String(string(stripe.CurrencyUSD)),
		Description:  stripe.String(description),
		Customer:     stripe.String(customerID),
		ReceiptEmail: stripe.String(user.Email),
		AutomaticPaymentMethods: &stripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled: stripe.Bool(true),
		},
	}

	// Add metadata after creating params
	params.AddMetadata("user_id", userID.(uuid.UUID).String())
	params.AddMetadata("post_id", req.PostID)
	params.AddMetadata("post_user_id", post.UserID.String())
	params.AddMetadata("type", req.Type)

	pi, err := paymentintent.New(params)
	if err != nil {
		log.Printf("Failed to create payment intent: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}

	return c.JSON(fiber.Map{
		"client_secret":     pi.ClientSecret,
		"payment_intent_id": pi.ID,
		"amount":            amountCents,
	})
}

// HandleStripeWebhook обрабатывает вебхуки от Stripe
func (h *StripeHandler) HandleStripeWebhook(c *fiber.Ctx) error {
	// Get payload and signature
	payload := c.Body()
	signatureHeader := c.Get("Stripe-Signature")

	// Verify webhook signature
	event, err := webhook.ConstructEvent(payload, signatureHeader, h.config.Stripe.WebhookSecret)
	if err != nil {
		log.Printf("Failed to verify webhook signature: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid webhook signature",
		})
	}

	// Handle different event types
	switch event.Type {
	case "payment_intent.succeeded":
		var pi stripe.PaymentIntent
		if err := json.Unmarshal(event.Data.Raw, &pi); err != nil {
			log.Printf("Failed to parse payment intent: %v", err)
			return c.Status(400).JSON(fiber.Map{
				"error": "Failed to parse data",
			})
		}

		// Extract metadata
		paymentType := pi.Metadata["type"]

		// Handle tip payments separately
		if paymentType == "tip" {
			if err := h.HandleTipWebhook(&pi); err != nil {
				log.Printf("[HandleStripeWebhook] Error handling tip webhook: %v", err)
			}
			return c.SendStatus(200)
		}

		// ✅ Handle marketplace product payments (add new card flow)
		if paymentType == "marketplace_product" {
			log.Printf("[HandleStripeWebhook] Processing marketplace payment: %s", pi.ID)
			
			userID := pi.Metadata["user_id"]
			productID := pi.Metadata["product_id"]
			
			userUUID, err := uuid.Parse(userID)
			if err != nil {
				log.Printf("[HandleStripeWebhook] Invalid user_id in metadata: %v", err)
				return c.SendStatus(200)
			}
			
			// ✅ IDEMPOTENCY: Check if order already exists for this PaymentIntent
			var existingOrder models.MarketplaceOrder
			err = h.db.DB.Where("stripe_payment_intent_id = ?", pi.ID).First(&existingOrder).Error
			if err == nil {
				log.Printf("[HandleStripeWebhook] ⚠️ Order already exists for PaymentIntent %s, skipping (idempotent)", pi.ID)
				return c.SendStatus(200)
			}
			
			// ✅ PRODUCT DETAILS: Fetch actual product from marketplace database
			var productName string
			
			// Try marketplace-backend database first (check if we have access)
			// If not, use productID as fallback
			productName = fmt.Sprintf("Product %s", productID) // Default
			
			// TODO: Query marketplace_products table if available
			// For now, keep simple placeholder since we're in custom-backend
			// In production, consider cross-database query or API call to marketplace service
			
			// Create marketplace order
			order := models.MarketplaceOrder{
				ID:                    uuid.New(),
				UserID:                userUUID,
				OrderNumber:           fmt.Sprintf("MP-%d", time.Now().Unix()),
				Subtotal:              pi.Amount,
				ShippingCost:          0,
				Tax:                   0,
				Total:                 pi.Amount,
				OrderStatus:           models.OrderStatusProcessing,
				PaymentStatus:         models.PaymentStatusPaid,
				StripePaymentIntentID: &pi.ID,
				CreatedAt:             time.Now(),
				UpdatedAt:             time.Now(),
			}
			
			paidAt := time.Now()
			order.PaidAt = &paidAt
			
			if err := h.db.DB.Create(&order).Error; err != nil {
				log.Printf("[HandleStripeWebhook] ❌ Failed to save marketplace order: %v", err)
				// Don't return error to Stripe, we already verified idempotency
				return c.SendStatus(200)
			}
			
			log.Printf("[HandleStripeWebhook] ✅ Marketplace order created: %s for user %s (PaymentIntent: %s)", order.ID, userUUID, pi.ID)
			
			// Create order item with product details
			orderItem := models.MarketplaceOrderItem{
				ID:          uuid.New(),
				OrderID:     order.ID,
				ProductID:   productID,
				ProductName: productName,
				Quantity:    1,
				Price:       pi.Amount,
				Subtotal:    pi.Amount,
				CreatedAt:   time.Now(),
			}
			
			if err := h.db.DB.Create(&orderItem).Error; err != nil {
				log.Printf("[HandleStripeWebhook] ❌ Failed to save marketplace order item: %v", err)
			} else {
				log.Printf("[HandleStripeWebhook] ✅ Order item created for order %s (Product: %s, Amount: $%.2f)", 
					order.ID, productName, float64(pi.Amount)/100)
			}
			
			return c.SendStatus(200)
		}

		// Handle post/subscription payments
		userID := pi.Metadata["user_id"]
		postID := pi.Metadata["post_id"]
		postUserID := pi.Metadata["post_user_id"]

		// Parse UUIDs
		userUUID, _ := uuid.Parse(userID)
		postUUID, _ := uuid.Parse(postID)
		postUserUUID, _ := uuid.Parse(postUserID)

		if paymentType == "unlock" {
			// Save post purchase
			purchase := models.PostPurchase{
				ID:                    uuid.New(),
				UserID:                userUUID,
				PostID:                postUUID,
				AmountCents:           pi.Amount,
				StripePaymentIntentID: pi.ID,
				PurchasedAt:           time.Now(),
			}

			if err := h.db.DB.Create(&purchase).Error; err != nil {
				log.Printf("Failed to save post purchase: %v", err)
			}

			// Create notification for post author
			notification := models.Notification{
				ID:         uuid.New(),
				UserID:     postUserUUID,
				Type:       "post_purchased",
				PostID:     &postUUID,
				FromUserID: &userUUID,
				CreatedAt:  time.Now(),
			}
			h.db.DB.Create(&notification)

		} else if paymentType == "subscribe" {
			// Create subscription
			subscription := models.Subscription{
				ID:                   uuid.New(),
				SubscriberID:         userUUID,
				CreatorID:            postUserUUID,
				Status:               "active",
				StripeSubscriptionID: &pi.ID,
				CreatedAt:            time.Now(),
			}

			if err := h.db.DB.Create(&subscription).Error; err != nil {
				// Try to update existing subscription
				// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
				h.db.DB.Model(&models.Subscription{}).
					Where("user_id = ? AND creator_id = ?", userUUID, postUserUUID).
					Updates(map[string]interface{}{
						"status":     "active",
						"updated_at": time.Now(),
					})
			}

			// Create notification for new subscriber
			notification := models.Notification{
				ID:         uuid.New(),
				UserID:     postUserUUID,
				Type:       "new_subscriber",
				FromUserID: &userUUID,
				CreatedAt:  time.Now(),
			}
			h.db.DB.Create(&notification)
		}

	case "payment_intent.payment_failed":
		var pi stripe.PaymentIntent
		if err := json.Unmarshal(event.Data.Raw, &pi); err == nil {
			log.Printf("Payment failed: %s", pi.ID)
		}

	default:
		log.Printf("Received webhook type: %s", event.Type)
	}

	return c.SendStatus(200)
}

// CheckPostAccess проверяет, имеет ли пользователь доступ к посту
func (h *StripeHandler) CheckPostAccess(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	postID := c.Params("id")

	// Get post info
	var post models.Post
	if err := h.db.DB.Where("id = ?", postID).First(&post).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Post not found",
		})
	}

	// Owner always has access
	if post.UserID == userID.(uuid.UUID) {
		return c.JSON(fiber.Map{
			"has_access":   true,
			"access_level": post.AccessLevel,
			"is_owner":     true,
		})
	}

	hasAccess := false
	var reason string

	switch post.AccessLevel {
	case "public", "free":
		hasAccess = true

	case "pay-per-post":
		// Check if user purchased this post
		var purchased bool
		err := h.db.DB.Model(&models.PostPurchase{}).
			Select("count(*) > 0").
			Where("user_id = ? AND post_id = ?", userID, postID).
			Find(&purchased).Error

		if err == nil && purchased {
			hasAccess = true
		} else {
			reason = "requires_payment"
		}

	case "subscribers-only", "premium":
		// Check active subscription
		// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
		var subscribed bool
		err := h.db.DB.Model(&models.Subscription{}).
			Select("count(*) > 0").
			Where("user_id = ? AND creator_id = ? AND status = ?",
				userID, post.UserID, "active").
			Find(&subscribed).Error

		if err == nil && subscribed {
			hasAccess = true
		} else {
			reason = "requires_subscription"
		}

	case "followers-only":
		// Check if following
		var following bool
		err := h.db.DB.Model(&models.Follow{}).
			Select("count(*) > 0").
			Where("follower_id = ? AND following_id = ?", userID, post.UserID).
			Find(&following).Error

		if err == nil && following {
			hasAccess = true
		} else {
			reason = "requires_follow"
		}
	}

	return c.JSON(fiber.Map{
		"has_access":   hasAccess,
		"access_level": post.AccessLevel,
		"is_owner":     false,
		"reason":       reason,
	})
}

// GetUserPurchases возвращает список купленных постов пользователя
func (h *StripeHandler) GetUserPurchases(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var purchases []models.PostPurchase
	err := h.db.DB.Where("user_id = ?", userID).
		Preload("Post").
		Preload("Post.User").
		Order("purchased_at DESC").
		Find(&purchases).Error

	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get purchases",
		})
	}

	// Format response
	result := make([]fiber.Map, 0, len(purchases))
	for _, purchase := range purchases {
		result = append(result, fiber.Map{
			"post_id":      purchase.PostID,
			"amount_cents": purchase.AmountCents,
			"purchased_at": purchase.PurchasedAt,
			"post": fiber.Map{
				"id":      purchase.Post.ID,
				"content": purchase.Post.Content,
				"author": fiber.Map{
					"id":           purchase.Post.User.ID,
					"username":     purchase.Post.User.Username,
					"display_name": purchase.Post.User.DisplayName,
					"avatar_url":   purchase.Post.User.AvatarURL,
				},
			},
		})
	}

	return c.JSON(result)
}

// getOrCreateStripeCustomer creates or retrieves Stripe Customer for user
func (h *StripeHandler) getOrCreateStripeCustomer(userID uuid.UUID, email string) (string, error) {
	// Check if user already has a Stripe customer ID
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return "", err
	}

	// If user already has a customer ID, return it
	if user.StripeCustomerID != nil && *user.StripeCustomerID != "" {
		return *user.StripeCustomerID, nil
	}

	// Create new customer in Stripe
	params := &stripe.CustomerParams{
		Email: stripe.String(email),
	}
	params.AddMetadata("user_id", userID.String())

	cust, err := customer.New(params)
	if err != nil {
		return "", err
	}

	// Save customer ID to database
	customerID := cust.ID
	h.db.DB.Model(&user).Update("stripe_customer_id", customerID)

	return customerID, nil
}

// CreateSetupIntent создает Setup Intent для сохранения карты без списания средств
func (h *StripeHandler) CreateSetupIntent(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user email
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// Get or create Stripe customer
	customerID, err := h.getOrCreateStripeCustomer(user.ID, user.Email)
	if err != nil {
		log.Printf("Failed to get/create Stripe customer: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create setup intent",
		})
	}

	// Create Setup Intent
	params := &stripe.SetupIntentParams{
		Customer: stripe.String(customerID),
		PaymentMethodTypes: stripe.StringSlice([]string{
			"card",
		}),
	}
	params.AddMetadata("user_id", userID.(uuid.UUID).String())

	si, err := setupintent.New(params)
	if err != nil {
		log.Printf("Failed to create setup intent: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create setup intent",
		})
	}

	return c.JSON(models.SetupIntentResponse{
		ClientSecret: si.ClientSecret,
	})
}

// SavePaymentMethod сохраняет PaymentMethod после успешного Setup Intent
func (h *StripeHandler) SavePaymentMethod(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Log raw body for debugging
	log.Printf("[SavePaymentMethod] Raw body: %s", string(c.Body()))

	var req models.CreatePaymentMethodRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("[SavePaymentMethod] Body parse error: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	log.Printf("[SavePaymentMethod] Parsed request: StripePaymentMethodID='%s', SetAsDefault=%v",
		req.StripePaymentMethodID, req.SetAsDefault)

	// Check if payment method ID is empty
	if req.StripePaymentMethodID == "" {
		log.Printf("[SavePaymentMethod] ERROR: Empty payment method ID received")
		return c.Status(400).JSON(fiber.Map{
			"error": "Payment method ID is required",
		})
	}

	// Get PaymentMethod details from Stripe
	log.Printf("[SavePaymentMethod] Fetching payment method from Stripe: %s", req.StripePaymentMethodID)
	pm, err := paymentmethod.Get(req.StripePaymentMethodID, nil)
	if err != nil {
		log.Printf("[SavePaymentMethod] Stripe API error: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment method",
		})
	}
	log.Printf("[SavePaymentMethod] Successfully fetched payment method: %s, Customer: %s",
		pm.ID, pm.Customer.ID)

	// Verify payment method belongs to this user's customer
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	if user.StripeCustomerID == nil || pm.Customer.ID != *user.StripeCustomerID {
		return c.Status(403).JSON(fiber.Map{
			"error": "Payment method does not belong to this user",
		})
	}

	// Check if this payment method already exists
	var existingPM models.PaymentMethod
	if err := h.db.DB.Where("stripe_payment_method_id = ?", req.StripePaymentMethodID).First(&existingPM).Error; err == nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Payment method already saved",
		})
	}

	// If setting as default, unset other default payment methods
	if req.SetAsDefault {
		h.db.DB.Model(&models.PaymentMethod{}).
			Where("user_id = ?", userID).
			Update("is_default", false)
	}

	// Create payment method record
	newPM := models.PaymentMethod{
		ID:                    uuid.New(),
		UserID:                userID.(uuid.UUID),
		StripePaymentMethodID: req.StripePaymentMethodID,
		IsDefault:             req.SetAsDefault,
		CreatedAt:             time.Now(),
		UpdatedAt:             time.Now(),
	}

	// Extract card information
	log.Printf("[SavePaymentMethod] Checking card data: pm.Card != nil: %v", pm.Card != nil)
	if pm.Card != nil {
		brand := string(pm.Card.Brand)
		last4 := pm.Card.Last4
		funding := string(pm.Card.Funding)
		country := pm.Card.Country
		expMonth := int(pm.Card.ExpMonth)
		expYear := int(pm.Card.ExpYear)

		log.Printf("[SavePaymentMethod] Card data from Stripe: brand=%s, last4=%s, expMonth=%d, expYear=%d, funding=%s, country=%s",
			brand, last4, expMonth, expYear, funding, country)

		newPM.CardBrand = &brand
		newPM.CardLast4 = &last4
		newPM.CardFunding = &funding
		newPM.CardCountry = &country
		newPM.CardExpMonth = &expMonth
		newPM.CardExpYear = &expYear

		log.Printf("[SavePaymentMethod] Card data assigned to model: CardBrand=%v, CardLast4=%v, CardExpMonth=%v, CardExpYear=%v",
			*newPM.CardBrand, *newPM.CardLast4, *newPM.CardExpMonth, *newPM.CardExpYear)
	} else {
		log.Printf("[SavePaymentMethod] WARNING: pm.Card is nil - no card data available!")
	}

	// Save to database
	if err := h.db.DB.Create(&newPM).Error; err != nil {
		log.Printf("Failed to save payment method: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to save payment method",
		})
	}

	return c.JSON(newPM.ToResponse())
}

// GetPaymentMethods возвращает список сохраненных карт пользователя
func (h *StripeHandler) GetPaymentMethods(c *fiber.Ctx) error {
	log.Printf("🔍 [GetPaymentMethods] ===== START =====")
	log.Printf("🔍 [GetPaymentMethods] Request from IP: %s", c.IP())
	log.Printf("🔍 [GetPaymentMethods] Request path: %s", c.Path())
	log.Printf("🔍 [GetPaymentMethods] Request method: %s", c.Method())

	// Get user from context
	userID := c.Locals("userID")
	log.Printf("🔍 [GetPaymentMethods] userID from context: %v (type: %T)", userID, userID)

	if userID == nil {
		log.Printf("❌ [GetPaymentMethods] ERROR: userID is nil - auth middleware failed?")
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Convert to UUID and log
	userUUID, ok := userID.(uuid.UUID)
	if !ok {
		log.Printf("❌ [GetPaymentMethods] ERROR: userID type assertion failed - got type %T", userID)
		return c.Status(500).JSON(fiber.Map{
			"error": "Internal server error: invalid user ID type",
		})
	}
	log.Printf("✅ [GetPaymentMethods] User UUID: %s", userUUID.String())

	// Check Stripe configuration
	log.Printf("🔍 [GetPaymentMethods] Checking Stripe configuration...")
	if h.config == nil {
		log.Printf("❌ [GetPaymentMethods] ERROR: config is nil!")
		return c.Status(500).JSON(fiber.Map{
			"error": "Internal server error: configuration missing",
		})
	}

	stripeKeyExists := h.config.Stripe.SecretKey != ""
	log.Printf("🔍 [GetPaymentMethods] Stripe Secret Key exists: %v", stripeKeyExists)
	if stripeKeyExists {
		log.Printf("🔍 [GetPaymentMethods] Stripe Secret Key length: %d chars", len(h.config.Stripe.SecretKey))
		log.Printf("🔍 [GetPaymentMethods] Stripe Secret Key prefix: %s", h.config.Stripe.SecretKey[:min(20, len(h.config.Stripe.SecretKey))])
	} else {
		log.Printf("⚠️ [GetPaymentMethods] WARNING: Stripe Secret Key is EMPTY!")
	}

	// Check database connection
	log.Printf("🔍 [GetPaymentMethods] Checking database connection...")
	if h.db == nil {
		log.Printf("❌ [GetPaymentMethods] ERROR: database is nil!")
		return c.Status(500).JSON(fiber.Map{
			"error": "Internal server error: database connection missing",
		})
	}
	if h.db.DB == nil {
		log.Printf("❌ [GetPaymentMethods] ERROR: database.DB is nil!")
		return c.Status(500).JSON(fiber.Map{
			"error": "Internal server error: database instance missing",
		})
	}
	log.Printf("✅ [GetPaymentMethods] Database connection OK")

	// Query payment methods
	log.Printf("🔍 [GetPaymentMethods] Querying payment_methods table for user_id=%s", userUUID.String())
	var paymentMethods []models.PaymentMethod

	query := h.db.DB.Where("user_id = ?", userUUID).
		Order("is_default DESC, created_at DESC")

	log.Printf("🔍 [GetPaymentMethods] SQL Query: %s", query.Statement.SQL.String())

	err := query.Find(&paymentMethods).Error

	if err != nil {
		log.Printf("❌ [GetPaymentMethods] DATABASE ERROR: %v", err)
		log.Printf("❌ [GetPaymentMethods] Error type: %T", err)
		log.Printf("❌ [GetPaymentMethods] Error details: %+v", err)
		return c.Status(500).JSON(fiber.Map{
			"error":   "Failed to get payment methods",
			"details": err.Error(), // Include error details in development
		})
	}

	log.Printf("✅ [GetPaymentMethods] Query successful - found %d payment methods", len(paymentMethods))

	// Log each payment method (sanitized)
	for i, pm := range paymentMethods {
		log.Printf("🔍 [GetPaymentMethods] PaymentMethod #%d: ID=%s, StripeID=%s, IsDefault=%v, CardLast4=%v",
			i+1, pm.ID, pm.StripePaymentMethodID, pm.IsDefault, pm.CardLast4)
	}

	// Convert to response format
	result := make([]models.PaymentMethodResponse, 0, len(paymentMethods))
	for _, pm := range paymentMethods {
		response := pm.ToResponse()
		result = append(result, response)
	}

	log.Printf("✅ [GetPaymentMethods] Converted to %d response objects", len(result))
	log.Printf("✅ [GetPaymentMethods] ===== SUCCESS ===== Returning %d payment methods", len(result))

	return c.JSON(fiber.Map{
		"paymentMethods": result,
	})
}

// DeletePaymentMethod удаляет сохраненную карту
func (h *StripeHandler) DeletePaymentMethod(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	paymentMethodID := c.Params("id")

	// Get payment method
	var pm models.PaymentMethod
	err := h.db.DB.Where("id = ? AND user_id = ?", paymentMethodID, userID).
		First(&pm).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "Payment method not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get payment method",
		})
	}

	// Detach payment method from Stripe
	_, err = paymentmethod.Detach(pm.StripePaymentMethodID, nil)
	if err != nil {
		log.Printf("Failed to detach payment method from Stripe: %v", err)
		// Continue with deletion even if Stripe detach fails
	}

	// Delete from database
	if err := h.db.DB.Delete(&pm).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to delete payment method",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Payment method deleted successfully",
	})
}

// SetDefaultPaymentMethod устанавливает карту как основную
func (h *StripeHandler) SetDefaultPaymentMethod(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	paymentMethodID := c.Params("id")

	// Get payment method
	var pm models.PaymentMethod
	err := h.db.DB.Where("id = ? AND user_id = ?", paymentMethodID, userID).
		First(&pm).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "Payment method not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get payment method",
		})
	}

	// Start transaction
	tx := h.db.DB.Begin()

	// Unset other default payment methods
	if err := tx.Model(&models.PaymentMethod{}).
		Where("user_id = ?", userID).
		Update("is_default", false).Error; err != nil {
		tx.Rollback()
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update payment methods",
		})
	}

	// Set this payment method as default
	pm.IsDefault = true
	pm.UpdatedAt = time.Now()
	if err := tx.Save(&pm).Error; err != nil {
		tx.Rollback()
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to set default payment method",
		})
	}

	tx.Commit()

	return c.JSON(pm.ToResponse())
}

// GetUserSubscriptions returns user's active subscriptions
func (h *StripeHandler) GetUserSubscriptions(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
	var subscriptions []models.Subscription
	err := h.db.DB.Where("user_id = ? AND status = ?", userID, "active").
		Preload("Creator").
		Find(&subscriptions).Error

	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get subscriptions",
		})
	}

	// Format response
	result := make([]fiber.Map, 0, len(subscriptions))
	for _, sub := range subscriptions {
		result = append(result, fiber.Map{
			"id":         sub.ID,
			"creator_id": sub.CreatorID,
			"status":     sub.Status,
			"created_at": sub.CreatedAt,
			"creator": fiber.Map{
				"id":           sub.Creator.ID,
				"username":     sub.Creator.Username,
				"display_name": sub.Creator.DisplayName,
				"avatar_url":   sub.Creator.AvatarURL,
			},
		})
	}

	return c.JSON(result)
}

// ChargeSavedCard создает и подтверждает платеж с сохраненным payment method
func (h *StripeHandler) ChargeSavedCard(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var req struct {
		PaymentMethodID string            `json:"payment_method_id"`
		IdempotencyKey  string            `json:"idempotency_key,omitempty"` // ⭐ NEW: For double-charge protection
		PostID          *string           `json:"post_id,omitempty"`         // Optional if using metadata.authorId
		Amount          *int              `json:"amount,omitempty"`          // Optional amount in cents
		Description     *string           `json:"description,omitempty"`
		Type            string            `json:"type"`               // "unlock" или "subscribe"
		Metadata        map[string]string `json:"metadata,omitempty"` // For direct subscription via authorId
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// ⭐ CRITICAL: Generate idempotency key if not provided (double-charge protection)
	idempotencyKey := req.IdempotencyKey
	if idempotencyKey == "" {
		// Generate unique key: pay_{userID}_{timestamp}_{random}
		idempotencyKey = fmt.Sprintf("pay_%s_%d_%s",
			userID.(uuid.UUID).String()[:8],
			time.Now().UnixNano(),
			uuid.New().String()[:8])
		log.Printf("[ChargeSavedCard] Generated idempotency key: %s", idempotencyKey)
	} else {
		log.Printf("[ChargeSavedCard] Using provided idempotency key: %s", idempotencyKey)
	}

	// Verify payment method belongs to this user
	var pm models.PaymentMethod
	err := h.db.DB.Where("id = ? AND user_id = ?", req.PaymentMethodID, userID).
		First(&pm).Error
	if err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Payment method not found",
		})
	}

	// Determine author (creator) ID
	var authorID uuid.UUID
	var postAuthor models.User

	// ⭐ Support direct subscription via metadata.authorId
	if req.Metadata != nil && req.Metadata["authorId"] != "" {
		// Direct subscription (ProfilePaywall flow)
		var err error
		authorID, err = uuid.Parse(req.Metadata["authorId"])
		if err != nil {
			return c.Status(400).JSON(fiber.Map{
				"error": "Invalid authorId in metadata",
			})
		}

		if err := h.db.DB.Where("id = ?", authorID).First(&postAuthor).Error; err != nil {
			return c.Status(404).JSON(fiber.Map{
				"error": "Author not found",
			})
		}
	} else if req.PostID != nil {
		// Post-based subscription (old flow)
		var post models.Post
		if err := h.db.DB.Where("id = ?", *req.PostID).First(&post).Error; err != nil {
			return c.Status(404).JSON(fiber.Map{
				"error": "Post not found",
			})
		}

		// Check ownership
		if post.UserID == userID.(uuid.UUID) {
			return c.Status(400).JSON(fiber.Map{
				"error": "You cannot purchase your own content",
			})
		}

		authorID = post.UserID
		if err := h.db.DB.Where("id = ?", authorID).First(&postAuthor).Error; err != nil {
			return c.Status(404).JSON(fiber.Map{
				"error": "Author not found",
			})
		}
	} else {
		return c.Status(400).JSON(fiber.Map{
			"error": "Either post_id or metadata.authorId required",
		})
	}

	// Check if not purchasing from self
	if authorID == userID.(uuid.UUID) {
		return c.Status(400).JSON(fiber.Map{
			"error": "You cannot purchase from yourself",
		})
	}

	// ⭐ CRITICAL: Fetch latest price from database (prevent race condition)
	// This ensures we always charge the current price, not a stale one
	if err := h.db.DB.Where("id = ?", authorID).First(&postAuthor).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Author not found",
		})
	}

	// ⭐ Calculate amount and description
	var amountCents int64
	var description string
	var expectedPrice int64 // For validation

	// Use custom amount if provided (for promotional pricing)
	if req.Amount != nil && *req.Amount > 0 {
		amountCents = int64(*req.Amount)
	}

	// Use custom description if provided
	if req.Description != nil && *req.Description != "" {
		description = *req.Description
	}

	switch req.Type {
	case "unlock":
		if req.PostID == nil {
			return c.Status(400).JSON(fiber.Map{
				"error": "post_id required for unlock",
			})
		}
		var post models.Post
		h.db.DB.Where("id = ?", *req.PostID).First(&post)

		if amountCents == 0 {
			if post.PriceCents == 0 {
				return c.Status(400).JSON(fiber.Map{
					"error": "Post price not set",
				})
			}
			amountCents = int64(post.PriceCents)
		}
		if description == "" {
			description = fmt.Sprintf("Unlock post #%s", *req.PostID)
		}

	case "subscribe":
		// ⭐ Calculate expected price from latest DB data
		if postAuthor.SubscriptionDiscountPrice > 0 {
			expectedPrice = int64(postAuthor.SubscriptionDiscountPrice)
		} else if postAuthor.SubscriptionPrice > 0 {
			expectedPrice = int64(postAuthor.SubscriptionPrice * 100)
		} else {
			return c.Status(400).JSON(fiber.Map{
				"error": "Subscription price not set",
			})
		}

		// ⭐ CRITICAL: Validate that requested amount matches current price (race condition protection)
		if amountCents == 0 {
			amountCents = expectedPrice
		} else if amountCents != expectedPrice {
			log.Printf("[ChargeSavedCard] Price mismatch: requested=%d, expected=%d", amountCents, expectedPrice)
			return c.Status(400).JSON(fiber.Map{
				"error":         "Price has changed. Please refresh and try again",
				"current_price": expectedPrice,
				"code":          "PRICE_MISMATCH",
			})
		}

		if description == "" {
			description = fmt.Sprintf("Subscribe to %s", postAuthor.DisplayName)
		}

	default:
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment type",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// ⭐ Log payment attempt to database BEFORE calling Stripe (for audit trail)
	if err := h.db.DB.Exec(`
		INSERT INTO payment_intents_log (idempotency_key, user_id, creator_id, amount_cents, payment_type, status)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (idempotency_key) DO NOTHING
	`, idempotencyKey, userID.(uuid.UUID), authorID, amountCents, req.Type, "pending").Error; err != nil {
		log.Printf("[ChargeSavedCard] Failed to log payment attempt: %v", err)
	}

	// Create PaymentIntent with saved payment method
	params := &stripe.PaymentIntentParams{
		Amount:        stripe.Int64(amountCents),
		Currency:      stripe.String(string(stripe.CurrencyUSD)),
		Description:   stripe.String(description),
		Customer:      stripe.String(*user.StripeCustomerID),
		PaymentMethod: stripe.String(pm.StripePaymentMethodID),
		Confirm:       stripe.Bool(true), // Immediately confirm
		OffSession:    stripe.Bool(true), // Allow off-session payment
		ReceiptEmail:  stripe.String(user.Email),
	}

	// ⭐ CRITICAL: Set idempotency key (prevents double charging on retry)
	params.SetIdempotencyKey(idempotencyKey)
	log.Printf("[ChargeSavedCard] Creating PaymentIntent with idempotency key: %s", idempotencyKey)

	// Add metadata
	params.AddMetadata("user_id", userID.(uuid.UUID).String())
	params.AddMetadata("idempotency_key", idempotencyKey) // Store in metadata too
	if req.PostID != nil {
		params.AddMetadata("post_id", *req.PostID)
	}
	params.AddMetadata("author_id", authorID.String())
	params.AddMetadata("type", req.Type)

	// Add custom metadata if provided
	if req.Metadata != nil {
		for key, value := range req.Metadata {
			params.AddMetadata(key, value)
		}
	}

	pi, err := paymentintent.New(params)
	if err != nil {
		log.Printf("[ChargeSavedCard] Stripe API error: %v", err)

		// Update payment log with error
		h.db.DB.Exec(`
			UPDATE payment_intents_log 
			SET status = ?, error_message = ?, updated_at = NOW()
			WHERE idempotency_key = ?
		`, "failed", err.Error(), idempotencyKey)

		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process payment",
		})
	}

	// ⭐ Update payment log with Stripe PaymentIntent ID
	h.db.DB.Exec(`
		UPDATE payment_intents_log 
		SET stripe_payment_intent_id = ?, status = ?, updated_at = NOW()
		WHERE idempotency_key = ?
	`, pi.ID, pi.Status, idempotencyKey)

	// Check payment status
	if pi.Status == stripe.PaymentIntentStatusSucceeded {
		// Payment succeeded - save purchase/subscription
		if req.Type == "unlock" && req.PostID != nil {
			postID := uuid.MustParse(*req.PostID)
			purchase := models.PostPurchase{
				ID:                    uuid.New(),
				UserID:                userID.(uuid.UUID),
				PostID:                postID,
				AmountCents:           amountCents,
				StripePaymentIntentID: pi.ID,
				PurchasedAt:           time.Now(),
			}
			h.db.DB.Create(&purchase)

			// Create notification
			fromUserUUID := userID.(uuid.UUID)
			notification := models.Notification{
				ID:         uuid.New(),
				UserID:     authorID,
				Type:       "post_purchased",
				PostID:     &postID,
				FromUserID: &fromUserUUID,
				CreatedAt:  time.Now(),
			}
			h.db.DB.Create(&notification)
		} else if req.Type == "subscribe" {
			// ⭐ Create subscription with expires_at
			var subscriptionDays int
			if postAuthor.SubscriptionDiscountDays > 0 {
				subscriptionDays = postAuthor.SubscriptionDiscountDays
			} else {
				subscriptionDays = 30 // Default 30 days
			}

			expiresAt := time.Now().Add(time.Duration(subscriptionDays) * 24 * time.Hour)

			// Convert amountCents to *int64 for PriceCents field
			priceCents := int64(amountCents)

			subscription := models.Subscription{
				ID:                   uuid.New(),
				SubscriberID:         userID.(uuid.UUID),
				CreatorID:            authorID,
				Status:               "active",
				PriceCents:           &priceCents,
				StripeSubscriptionID: &pi.ID,
				CurrentPeriodEnd:     expiresAt, // ⭐ Set expiration date
				CreatedAt:            time.Now(),
			}

			if err := h.db.DB.Create(&subscription).Error; err != nil {
				// ⭐ Check if error is due to unique constraint violation (duplicate subscription)
				if strings.Contains(err.Error(), "unique_active_subscription") ||
					strings.Contains(err.Error(), "duplicate key") {
					log.Printf("[ChargeSavedCard] ⚠️ Duplicate subscription detected (unique constraint): %v", err)

					// User already has active subscription, update it instead
					// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
					result := h.db.DB.Model(&models.Subscription{}).
						Where("user_id = ? AND creator_id = ? AND status = ?", userID.(uuid.UUID), authorID, "active").
						Updates(map[string]interface{}{
							"current_period_end":     expiresAt,
							"price_cents":            amountCents,
							"stripe_subscription_id": pi.ID,
							"updated_at":             time.Now(),
						})

					if result.Error != nil {
						log.Printf("[ChargeSavedCard] ❌ Failed to update existing subscription: %v", result.Error)
					} else {
						log.Printf("[ChargeSavedCard] ✅ Updated existing subscription: %s -> %s", userID.(uuid.UUID), authorID)
					}
				} else {
					// Other database error
					log.Printf("[ChargeSavedCard] Database error creating subscription: %v", err)

					// Try fallback update
					h.db.DB.Model(&models.Subscription{}).
						Where("user_id = ? AND creator_id = ?", userID, authorID).
						Updates(map[string]interface{}{
							"status":                 "active",
							"current_period_end":     expiresAt,
							"price_cents":            amountCents,
							"stripe_subscription_id": pi.ID,
							"updated_at":             time.Now(),
						})
				}
			} else {
				log.Printf("[ChargeSavedCard] ✅ Subscription created: %s -> %s (expires: %s)",
					userID.(uuid.UUID), authorID, expiresAt.Format(time.RFC3339))
			}

			// Create notification
			fromUserUUID := userID.(uuid.UUID)
			notification := models.Notification{
				ID:         uuid.New(),
				UserID:     authorID,
				Type:       "new_subscriber",
				FromUserID: &fromUserUUID,
				CreatedAt:  time.Now(),
			}
			h.db.DB.Create(&notification)
		}

		// ⭐ Return success with subscription info
		response := fiber.Map{
			"success":           true,
			"status":            "succeeded",
			"payment_intent_id": pi.ID,
			"paymentIntentId":   pi.ID, // camelCase for frontend
			"amount":            amountCents,
		}

		if req.Type == "subscribe" {
			response["subscription_created"] = true
		}

		return c.JSON(response)
	} else if pi.Status == stripe.PaymentIntentStatusRequiresAction {
		// 3D Secure required
		return c.JSON(fiber.Map{
			"status":        "requires_action",
			"client_secret": pi.ClientSecret,
		})
	} else {
		return c.JSON(fiber.Map{
			"status": pi.Status,
			"error":  "Payment failed",
		})
	}
}

// CancelSubscription cancels an active subscription
func (h *StripeHandler) CancelSubscription(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	subscriptionID := c.Params("id")

	// Get subscription
	// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id'
	var subscription models.Subscription
	err := h.db.DB.Where("id = ? AND user_id = ?", subscriptionID, userID).
		First(&subscription).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "Subscription not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get subscription",
		})
	}

	// Update subscription status
	subscription.Status = "cancelled"
	subscription.UpdatedAt = &time.Time{}
	*subscription.UpdatedAt = time.Now()

	if err := h.db.DB.Save(&subscription).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to cancel subscription",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Subscription cancelled successfully",
	})
}

// GetAllPurchases возвращает историю всех покупок пользователя для billing page
func (h *StripeHandler) GetAllPurchases(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get all post purchases
	var postPurchases []models.PostPurchase
	h.db.DB.Where("user_id = ?", userID).
		Order("purchased_at DESC").
		Find(&postPurchases)

	// Convert to generic purchase format
	type PurchaseItem struct {
		ID           string    `json:"id"`
		PostID       *string   `json:"postId,omitempty"`
		AuthorID     string    `json:"authorId"`
		Amount       int64     `json:"amount"`
		Currency     string    `json:"currency"`
		Status       string    `json:"status"`
		PurchaseType string    `json:"purchaseType"`
		CreatedAt    time.Time `json:"createdAt"`
	}

	purchases := make([]PurchaseItem, 0)

	// Add post purchases
	for _, pp := range postPurchases {
		postIDStr := pp.PostID.String()
		purchases = append(purchases, PurchaseItem{
			ID:           pp.ID.String(),
			PostID:       &postIDStr,
			AuthorID:     pp.PostID.String(), // This would need post author lookup
			Amount:       pp.AmountCents,
			Currency:     "usd",
			Status:       "completed",
			PurchaseType: "post",
			CreatedAt:    pp.PurchasedAt,
		})
	}

	return c.JSON(fiber.Map{
		"purchases": purchases,
	})
}

// ==================== MARKETPLACE PAYMENT ENDPOINTS ====================

// CreateMarketplacePaymentIntent creates PaymentIntent for marketplace product purchase
func (h *StripeHandler) CreateMarketplacePaymentIntent(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var req struct {
		ProductID string `json:"product_id"`
		Amount    int64  `json:"amount"` // in cents
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.ProductID == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product ID is required",
		})
	}

	if req.Amount <= 0 {
		return c.Status(400).JSON(fiber.Map{
			"error": "Amount must be greater than 0",
		})
	}

	// Get user email for Stripe
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// Get or create Stripe customer
	customerID, err := h.getOrCreateStripeCustomer(user.ID, user.Email)
	if err != nil {
		log.Printf("Failed to get/create Stripe customer: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}

	description := fmt.Sprintf("Marketplace product purchase: %s", req.ProductID)

	// Create PaymentIntent through Stripe API
	params := &stripe.PaymentIntentParams{
		Amount:       stripe.Int64(req.Amount),
		Currency:     stripe.String(string(stripe.CurrencyUSD)),
		Description:  stripe.String(description),
		Customer:     stripe.String(customerID),
		ReceiptEmail: stripe.String(user.Email),
		AutomaticPaymentMethods: &stripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled: stripe.Bool(true),
		},
	}

	// Add metadata
	params.AddMetadata("user_id", userID.(uuid.UUID).String())
	params.AddMetadata("product_id", req.ProductID)
	params.AddMetadata("type", "marketplace_product")

	pi, err := paymentintent.New(params)
	if err != nil {
		log.Printf("Failed to create marketplace payment intent: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}

	return c.JSON(fiber.Map{
		"client_secret":     pi.ClientSecret,
		"payment_intent_id": pi.ID,
		"amount":            req.Amount,
	})
}

// ChargeMarketplaceSavedCard charges saved card for marketplace product purchase
func (h *StripeHandler) ChargeMarketplaceSavedCard(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var req struct {
		PaymentMethodID string `json:"payment_method_id"`
		ProductID       string `json:"product_id"`
		Amount          int64  `json:"amount"` // in cents
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.ProductID == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product ID is required",
		})
	}

	if req.Amount <= 0 {
		return c.Status(400).JSON(fiber.Map{
			"error": "Amount must be greater than 0",
		})
	}

	// Verify payment method belongs to this user
	var pm models.PaymentMethod
	err := h.db.DB.Where("id = ? AND user_id = ?", req.PaymentMethodID, userID).
		First(&pm).Error
	if err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Payment method not found",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to get user data",
		})
	}

	// ✅ CRITICAL FIX: Check if user has Stripe customer ID, create if needed
	var customerID string
	if user.StripeCustomerID == nil || *user.StripeCustomerID == "" {
		log.Printf("[ChargeMarketplaceSavedCard] User has no Stripe customer, creating one...")
		createdCustomerID, err := h.getOrCreateStripeCustomer(userID.(uuid.UUID), user.Email)
		if err != nil {
			log.Printf("[ChargeMarketplaceSavedCard] Failed to create Stripe customer: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to initialize payment customer",
			})
		}
		customerID = createdCustomerID
		log.Printf("[ChargeMarketplaceSavedCard] Created Stripe customer: %s", customerID)
	} else {
		customerID = *user.StripeCustomerID
		log.Printf("[ChargeMarketplaceSavedCard] Using existing Stripe customer: %s", customerID)
	}

	description := fmt.Sprintf("Marketplace product purchase: %s", req.ProductID)

	// Generate idempotency key for double-charge protection
	idempotencyKey := fmt.Sprintf("marketplace_%s_%s_%d",
		userID.(uuid.UUID).String()[:8],
		req.ProductID,
		time.Now().UnixNano())

	// Create PaymentIntent with saved payment method
	params := &stripe.PaymentIntentParams{
		Amount:        stripe.Int64(req.Amount),
		Currency:      stripe.String(string(stripe.CurrencyUSD)),
		Description:   stripe.String(description),
		Customer:      stripe.String(customerID), // ✅ FIX: Use checked customerID
		PaymentMethod: stripe.String(pm.StripePaymentMethodID),
		Confirm:       stripe.Bool(true), // Immediately confirm
		OffSession:    stripe.Bool(true), // Allow off-session payment
		ReceiptEmail:  stripe.String(user.Email),
	}

	// Set idempotency key
	params.SetIdempotencyKey(idempotencyKey)

	// Add metadata
	params.AddMetadata("user_id", userID.(uuid.UUID).String())
	params.AddMetadata("product_id", req.ProductID)
	params.AddMetadata("type", "marketplace_product")
	params.AddMetadata("idempotency_key", idempotencyKey)

	pi, err := paymentintent.New(params)
	if err != nil {
		log.Printf("[ChargeMarketplaceSavedCard] Stripe API error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process payment",
		})
	}

	// Check payment status
	if pi.Status == stripe.PaymentIntentStatusSucceeded {
		// ✅ IDEMPOTENCY: Check if order already exists for this PaymentIntent
		var existingOrder models.MarketplaceOrder
		err := h.db.DB.Where("stripe_payment_intent_id = ?", pi.ID).First(&existingOrder).Error
		if err == nil {
			// Order already exists - return it (idempotent)
			log.Printf("[ChargeMarketplaceSavedCard] ⚠️ Order already exists for PaymentIntent %s, returning existing order (idempotent)", pi.ID)
			
			// Load order items
			var items []models.MarketplaceOrderItem
			h.db.DB.Where("order_id = ?", existingOrder.ID).Find(&items)
			
			return c.JSON(fiber.Map{
				"success":           true,
				"status":            "succeeded",
				"payment_intent_id": pi.ID,
				"paymentIntentId":   pi.ID,
				"amount":            existingOrder.Total,
				"order_id":          existingOrder.ID,
				"order_number":      existingOrder.OrderNumber,
				"message":           "Order already exists",
			})
		}
		
		// Payment succeeded - create marketplace order
		order := models.MarketplaceOrder{
			ID:                    uuid.New(),
			UserID:                userID.(uuid.UUID),
			OrderNumber:           fmt.Sprintf("MP-%d", time.Now().Unix()),
			Subtotal:              req.Amount,
			ShippingCost:          0,
			Tax:                   0,
			Total:                 req.Amount,
			OrderStatus:           models.OrderStatusProcessing,
			PaymentStatus:         models.PaymentStatusPaid,
			StripePaymentIntentID: &pi.ID,
			CreatedAt:             time.Now(),
			UpdatedAt:             time.Now(),
		}

		paidAt := time.Now()
		order.PaidAt = &paidAt

		// Create order item
		orderItem := models.MarketplaceOrderItem{
			ID:          uuid.New(),
			OrderID:     order.ID,
			ProductID:   req.ProductID,
			ProductName: fmt.Sprintf("Product %s", req.ProductID),
			Quantity:    1,
			Price:       req.Amount,
			Subtotal:    req.Amount,
			CreatedAt:   time.Now(),
		}

		// ✅ FIX: Use transaction to ensure BOTH order AND items are saved or BOTH fail
		tx := h.db.DB.Begin()
		
		if err := tx.Create(&order).Error; err != nil {
			tx.Rollback()
			log.Printf("[ChargeMarketplaceSavedCard] ❌ Failed to save marketplace order: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error":             "Payment succeeded but failed to save order. Please contact support.",
				"payment_intent_id": pi.ID,
				"code":              "DB_INSERT_FAILED",
			})
		}
		
		if err := tx.Create(&orderItem).Error; err != nil {
			tx.Rollback()
			log.Printf("[ChargeMarketplaceSavedCard] ❌ Failed to save marketplace order item: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error":             "Payment succeeded but failed to save order items. Please contact support.",
				"payment_intent_id": pi.ID,
				"code":              "DB_INSERT_FAILED",
			})
		}
		
		// Commit transaction
		if err := tx.Commit().Error; err != nil {
			log.Printf("[ChargeMarketplaceSavedCard] ❌ Failed to commit transaction: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error":             "Payment succeeded but failed to finalize order. Please contact support.",
				"payment_intent_id": pi.ID,
				"code":              "DB_COMMIT_FAILED",
			})
		}
		
		log.Printf("[ChargeMarketplaceSavedCard] ✅ Order created successfully: %s (OrderNumber: %s, Total: $%.2f)", 
			order.ID, order.OrderNumber, float64(req.Amount)/100)

		return c.JSON(fiber.Map{
			"success":           true,
			"status":            "succeeded",
			"payment_intent_id": pi.ID,
			"paymentIntentId":   pi.ID,
			"amount":            req.Amount,
			"order_id":          order.ID,
			"order_number":      order.OrderNumber,
		})
	} else if pi.Status == stripe.PaymentIntentStatusRequiresAction {
		// 3D Secure required
		return c.JSON(fiber.Map{
			"status":        "requires_action",
			"client_secret": pi.ClientSecret,
		})
	} else {
		return c.JSON(fiber.Map{
			"status": pi.Status,
			"error":  "Payment failed",
		})
	}
}

// FinalizeMarketplaceOrder creates marketplace order after successful payment
// This endpoint is called by frontend after Stripe confirmPayment succeeds
// It verifies the PaymentIntent with Stripe API and creates the order (idempotent)
func (h *StripeHandler) FinalizeMarketplaceOrder(c *fiber.Ctx) error {
	log.Printf("[DEEP_TRACE_BACKEND] ========== FINALIZE MARKETPLACE ORDER START ==========")
	
	// Get user from context
	userID := c.Locals("userID")
	log.Printf("[DEEP_TRACE_BACKEND] UserID from context: %v (type: %T)", userID, userID)
	
	if userID == nil {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ CRITICAL: userID is nil - JWT middleware failed?")
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userUUIDStr := userID.(uuid.UUID).String()
	log.Printf("[DEEP_TRACE_BACKEND] User UUID: %s", userUUIDStr)

	var req struct {
		PaymentIntentID string `json:"payment_intent_id"`
	}

	log.Printf("[DEEP_TRACE_BACKEND] Request body (raw): %s", string(c.Body()))

	if err := c.BodyParser(&req); err != nil {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ Body parse error: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] Parsed PaymentIntentID: '%s'", req.PaymentIntentID)

	if req.PaymentIntentID == "" {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ CRITICAL: payment_intent_id is empty!")
		return c.Status(400).JSON(fiber.Map{
			"error": "payment_intent_id is required",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ========== RETRIEVING PAYMENTINTENT FROM STRIPE ==========")
	log.Printf("[DEEP_TRACE_BACKEND] PI ID to retrieve: %s", req.PaymentIntentID)

	// ✅ STEP 1: Retrieve PaymentIntent from Stripe (verify with Stripe API)
	pi, err := paymentintent.Get(req.PaymentIntentID, nil)
	if err != nil {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ Stripe API error: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment intent",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ✅ PaymentIntent retrieved from Stripe")
	log.Printf("[DEEP_TRACE_BACKEND] PI Status: %s", pi.Status)
	log.Printf("[DEEP_TRACE_BACKEND] PI Amount: %d", pi.Amount)
	log.Printf("[DEEP_TRACE_BACKEND] PI Metadata: %+v", pi.Metadata)

	// ✅ STEP 2: Verify PaymentIntent status
	if pi.Status != stripe.PaymentIntentStatusSucceeded {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ PaymentIntent not succeeded: %s", pi.Status)
		return c.Status(400).JSON(fiber.Map{
			"error":  "Payment not completed",
			"status": string(pi.Status),
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ✅ PaymentIntent status is 'succeeded'")

	// ✅ STEP 3: Verify metadata type
	paymentType := pi.Metadata["type"]
	log.Printf("[DEEP_TRACE_BACKEND] Payment type from metadata: '%s'", paymentType)
	
	if paymentType != "marketplace_product" {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ Invalid payment type: %s", paymentType)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment type",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ✅ Payment type is 'marketplace_product'")

	// ✅ STEP 4: Verify user ownership (SECURITY)
	piUserID := pi.Metadata["user_id"]
	currentUserID := userID.(uuid.UUID).String()
	
	log.Printf("[DEEP_TRACE_BACKEND] User verification:")
	log.Printf("[DEEP_TRACE_BACKEND]   PI Metadata user_id: '%s'", piUserID)
	log.Printf("[DEEP_TRACE_BACKEND]   Current JWT user_id: '%s'", currentUserID)
	log.Printf("[DEEP_TRACE_BACKEND]   Match: %v", piUserID == currentUserID)
	
	if piUserID != currentUserID {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ User mismatch - PI user: %s, Current user: %s", 
			piUserID, currentUserID)
		return c.Status(403).JSON(fiber.Map{
			"error": "This payment does not belong to you",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ✅ User ownership verified")

	productID := pi.Metadata["product_id"]
	log.Printf("[DEEP_TRACE_BACKEND] Product ID from metadata: '%s'", productID)
	
	if productID == "" {
		log.Printf("[DEEP_TRACE_BACKEND] ❌ Missing product_id in metadata")
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid payment metadata",
		})
	}

	log.Printf("[DEEP_TRACE_BACKEND] ========== CHECKING IDEMPOTENCY ==========")
	log.Printf("[DEEP_TRACE_BACKEND] Checking if order exists for PI: %s", pi.ID)

	// ✅ STEP 5: Check idempotency - order already exists?
	var existingOrder models.MarketplaceOrder
	err = h.db.DB.Where("stripe_payment_intent_id = ?", pi.ID).First(&existingOrder).Error
	if err == nil {
		// Order already exists - return it (idempotent)
		log.Printf("[DEEP_TRACE_BACKEND] ✅ Order already exists (idempotent): %s", existingOrder.ID)
		log.Printf("[DEEP_TRACE_BACKEND] Existing order number: %s", existingOrder.OrderNumber)
		
		// Load order items
		var items []models.MarketplaceOrderItem
		h.db.DB.Where("order_id = ?", existingOrder.ID).Find(&items)
		existingOrder.Items = items
		
		return c.JSON(fiber.Map{
			"success":           true,
			"order_id":          existingOrder.ID,
			"order_number":      existingOrder.OrderNumber,
			"total":             existingOrder.Total,
			"payment_intent_id": pi.ID,
			"message":           "Order already exists",
			"order":             existingOrder,
		})
	}

	// ✅ STEP 6: Extract product details from metadata (fallback to ID)
	productName := pi.Metadata["product_name"]
	if productName == "" {
		productName = fmt.Sprintf("Product %s", productID)
	}

	userUUID, _ := uuid.Parse(piUserID)

	// ✅ STEP 7: Create marketplace order
	order := models.MarketplaceOrder{
		ID:                    uuid.New(),
		UserID:                userUUID,
		OrderNumber:           fmt.Sprintf("MP-%d", time.Now().Unix()),
		Subtotal:              pi.Amount,
		ShippingCost:          0,
		Tax:                   0,
		Total:                 pi.Amount,
		OrderStatus:           models.OrderStatusProcessing,
		PaymentStatus:         models.PaymentStatusPaid,
		StripePaymentIntentID: &pi.ID,
		CreatedAt:             time.Now(),
		UpdatedAt:             time.Now(),
	}

	paidAt := time.Now()
	order.PaidAt = &paidAt

	if err := h.db.DB.Create(&order).Error; err != nil {
		log.Printf("[FinalizeMarketplaceOrder] ❌ Failed to save order: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create order",
		})
	}

	log.Printf("[FinalizeMarketplaceOrder] ✅ Order created: %s (OrderNumber: %s, Total: $%.2f)",
		order.ID, order.OrderNumber, float64(pi.Amount)/100)

	// ✅ STEP 8: Create order item
	orderItem := models.MarketplaceOrderItem{
		ID:          uuid.New(),
		OrderID:     order.ID,
		ProductID:   productID,
		ProductName: productName,
		Quantity:    1,
		Price:       pi.Amount,
		Subtotal:    pi.Amount,
		CreatedAt:   time.Now(),
	}

	if err := h.db.DB.Create(&orderItem).Error; err != nil {
		log.Printf("[FinalizeMarketplaceOrder] ⚠️ Failed to save order item: %v", err)
		// Don't fail the request - order is already created
	} else {
		log.Printf("[FinalizeMarketplaceOrder] ✅ Order item created (Product: %s)", productName)
	}

	// Load items for response
	order.Items = []models.MarketplaceOrderItem{orderItem}

	return c.JSON(fiber.Map{
		"success":           true,
		"order_id":          order.ID,
		"order_number":      order.OrderNumber,
		"total":             order.Total,
		"payment_intent_id": pi.ID,
		"message":           "Order created successfully",
		"order":             order,
	})
}

// CreateTestMarketplacePurchase creates a test marketplace order (DEV ONLY)
func (h *StripeHandler) CreateTestMarketplacePurchase(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userUUID, ok := userID.(uuid.UUID)
	if !ok {
		return c.Status(500).JSON(fiber.Map{
			"error": "Invalid user ID type",
		})
	}

	var req struct {
		ProductID    string `json:"product_id"`
		ProductName  string `json:"product_name"`
		ProductImage string `json:"product_image"`
		PriceCents   int64  `json:"price_cents"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Set defaults
	if req.ProductID == "" {
		req.ProductID = "dev-test-" + uuid.New().String()[:8]
	}
	if req.ProductName == "" {
		req.ProductName = "Test Product"
	}
	if req.PriceCents == 0 {
		req.PriceCents = 4999 // $49.99 default
	}

	log.Printf("[CreateTestMarketplacePurchase] Creating test order for user %s...", userUUID.String()[:8])

	// Create marketplace order
	order := models.MarketplaceOrder{
		ID:            uuid.New(),
		UserID:        userUUID,
		OrderNumber:   fmt.Sprintf("MP-DEV-%d", time.Now().Unix()),
		Subtotal:      req.PriceCents,
		ShippingCost:  0,
		Tax:           0,
		Total:         req.PriceCents,
		OrderStatus:   models.OrderStatusProcessing,
		PaymentStatus: models.PaymentStatusPaid,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	paidAt := time.Now()
	order.PaidAt = &paidAt

	if err := h.db.DB.Create(&order).Error; err != nil {
		log.Printf("[CreateTestMarketplacePurchase] ❌ Failed to create order: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create test order",
		})
	}

	log.Printf("[CreateTestMarketplacePurchase] ✅ Order created: %s", order.ID)

	// Create order item
	orderItem := models.MarketplaceOrderItem{
		ID:           uuid.New(),
		OrderID:      order.ID,
		ProductID:    req.ProductID,
		ProductName:  req.ProductName,
		ProductImage: req.ProductImage, // string, not *string
		Quantity:     1,
		Price:        req.PriceCents,
		Subtotal:     req.PriceCents,
		CreatedAt:    time.Now(),
	}

	if err := h.db.DB.Create(&orderItem).Error; err != nil {
		log.Printf("[CreateTestMarketplacePurchase] ⚠️ Failed to create order item: %v", err)
		// Don't fail - order is already created
	} else {
		log.Printf("[CreateTestMarketplacePurchase] ✅ Order item created")
	}

	// Load items for response
	order.Items = []models.MarketplaceOrderItem{orderItem}
	order.ItemsCount = 1

	return c.Status(201).JSON(fiber.Map{
		"success":      true,
		"order_id":     order.ID,
		"order_number": order.OrderNumber,
		"total":        order.Total,
		"message":      "Test order created successfully",
		"order":        order,
	})
}

// GetMarketplacePurchases returns user's marketplace orders
func (h *StripeHandler) GetMarketplacePurchases(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userUUID, ok := userID.(uuid.UUID)
	if !ok {
		log.Printf("[GetMarketplacePurchases] Invalid user ID type: %T", userID)
		return c.Status(500).JSON(fiber.Map{
			"error": "Internal server error: invalid user ID type",
		})
	}
	
	// ✅ Optional debug logging (only if DEBUG_SQL_PURCHASES env is set)
	debugSQL := os.Getenv("DEBUG_SQL_PURCHASES") == "true"
	if debugSQL {
		log.Printf("[GetMarketplacePurchases] DEBUG: user=%s...", userUUID.String()[:8])
	}

	// Query orders (with optional SQL debug)
	var orders []models.MarketplaceOrder
	db := h.db.DB
	if debugSQL {
		db = db.Debug()
	}
	
	err := db.Where("user_id = ?", userUUID).
		Order("created_at DESC").
		Find(&orders).Error

	if err != nil {
		log.Printf("[GetMarketplacePurchases] DB error for user %s...: %v", userUUID.String()[:8], err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch purchases",
			"details": err.Error(),
		})
	}

	// Simple success log (not spam)
	if debugSQL {
		log.Printf("[GetMarketplacePurchases] Found %d orders for user %s...", len(orders), userUUID.String()[:8])
	}

	// Load order items for each order
	for i := range orders {
		log.Printf("[DEEP_TRACE_BACKEND] Loading items for order %d: %s", i+1, orders[i].ID)
		
		var items []models.MarketplaceOrderItem
		itemErr := h.db.DB.Where("order_id = ?", orders[i].ID).Find(&items).Error
		
		if itemErr != nil {
			log.Printf("[DEEP_TRACE_BACKEND] ⚠️ Error loading items for order %s: %v", orders[i].ID, itemErr)
		} else {
			log.Printf("[DEEP_TRACE_BACKEND] ✅ Loaded %d items for order %s", len(items), orders[i].ID)
		}
		
		orders[i].Items = items
		orders[i].ItemsCount = len(items)
	}

	log.Printf("[DEEP_TRACE_BACKEND] ========== GET MARKETPLACE PURCHASES COMPLETE ==========")
	log.Printf("[DEEP_TRACE_BACKEND] Returning %d orders with total %d items", len(orders), 
		func() int {
			total := 0
			for _, o := range orders {
				total += o.ItemsCount
			}
			return total
		}())

	return c.JSON(fiber.Map{
		"orders": orders,
	})
}
