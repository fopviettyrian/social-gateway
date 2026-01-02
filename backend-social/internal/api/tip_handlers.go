package api

import (
	"fmt"
	"log"
	"time"

	"custom-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stripe/stripe-go/v74"
	"github.com/stripe/stripe-go/v74/paymentintent"
)

type CreateTipRequest struct {
	RecipientID     string  `json:"recipient_id"`
	AuthorID        string  `json:"authorId"` // For compatibility
	Amount          float64 `json:"amount"`
	Message         string  `json:"message"`
	PaymentMethodID string  `json:"payment_method_id"`
}

type TipResponse struct {
	Success      bool   `json:"success"`
	TipID        string `json:"tip_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
}

// CreateTipIntent creates a Stripe payment intent for a tip/donation
func (h *StripeHandler) CreateTipIntent(c *fiber.Ctx) error {
	log.Printf("[TIP] ===== CreateTipIntent START =====")

	// Get authenticated user
	userID := c.Locals("userID")
	if userID == nil {
		log.Printf("[TIP] ❌ Unauthorized access attempt")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}
	log.Printf("[TIP] ✅ User authenticated: %v", userID)

	var req CreateTipRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("[TIP] ❌ Body parse error: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}
	log.Printf("[TIP] 📦 Request parsed: Amount=$%.2f, RecipientID=%s, Message=%s",
		req.Amount, req.RecipientID, req.Message)

	// Determine recipient ID (support both field names)
	recipientID := req.RecipientID
	if recipientID == "" {
		recipientID = req.AuthorID
	}

	if recipientID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Recipient ID is required",
		})
	}

	// Validate amount
	if req.Amount <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Amount must be greater than 0",
		})
	}

	// Convert amount to cents
	amountCents := int64(req.Amount * 100)

	userUUID := userID.(uuid.UUID)

	// Prevent self-tipping
	if userUUID.String() == recipientID {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "You cannot send a tip to yourself",
		})
	}

	// Parse recipient UUID
	recipientUUID, err := uuid.Parse(recipientID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid recipient ID",
		})
	}

	// Get user info
	var user models.User
	if err := h.db.DB.Where("id = ?", userUUID).First(&user).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user information",
		})
	}

	// Get recipient info
	var recipient models.User
	if err := h.db.DB.Where("id = ?", recipientUUID).First(&recipient).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Recipient not found",
		})
	}

	// Create tip record in database
	var tipID uuid.UUID
	var message *string
	if req.Message != "" {
		message = &req.Message
		log.Printf("[TIP] 💬 Message attached: '%s'", req.Message)
	}

	tip := models.Tip{
		ID:          uuid.New(),
		SenderID:    userUUID,
		RecipientID: recipientUUID,
		AmountCents: int(amountCents),
		Message:     message,
		Status:      models.TipStatusPending,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if err := h.db.DB.Create(&tip).Error; err != nil {
		log.Printf("[TIP] ❌ Database error creating tip: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create tip",
		})
	}
	tipID = tip.ID
	log.Printf("[TIP] ✅ Tip record created in DB: %s", tipID)

	// Get or create Stripe customer
	customerID, err := h.getOrCreateStripeCustomer(userUUID, user.Email)
	if err != nil {
		log.Printf("[CreateTipIntent] Failed to get/create customer: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create payment",
		})
	}

	// Create Stripe PaymentIntent
	params := &stripe.PaymentIntentParams{
		Amount:       stripe.Int64(amountCents),
		Currency:     stripe.String(string(stripe.CurrencyUSD)),
		Customer:     stripe.String(customerID),
		Description:  stripe.String(fmt.Sprintf("Tip to %s", recipient.DisplayName)),
		ReceiptEmail: stripe.String(user.Email),
	}

	// If payment method is provided, use it and confirm immediately
	if req.PaymentMethodID != "" {
		log.Printf("[TIP] 💳 Using provided payment method: %s", req.PaymentMethodID)
		params.PaymentMethod = stripe.String(req.PaymentMethodID)
		params.Confirm = stripe.Bool(true)
		params.OffSession = stripe.Bool(true)
	} else {
		// Use automatic payment methods if no specific method provided
		params.AutomaticPaymentMethods = &stripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled: stripe.Bool(true),
		}
	}

	// Add metadata
	params.AddMetadata("type", "tip")
	params.AddMetadata("tip_id", tipID.String())
	params.AddMetadata("sender_id", userUUID.String())
	params.AddMetadata("recipient_id", recipientUUID.String())
	params.AddMetadata("sender_email", user.Email)

	// If recipient has Stripe Connect account, use destination charge
	if recipient.StripeAccountID != "" {
		params.TransferData = &stripe.PaymentIntentTransferDataParams{
			Destination: stripe.String(recipient.StripeAccountID),
		}
		// Platform fee (e.g., 10%)
		platformFeeCents := amountCents / 10
		params.ApplicationFeeAmount = stripe.Int64(platformFeeCents)
	}

	pi, err := paymentintent.New(params)
	if err != nil {
		log.Printf("[CreateTipIntent] Error creating PaymentIntent: %v", err)

		// Update tip status to failed
		h.db.DB.Model(&tip).Update("status", models.TipStatusFailed)

		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create payment intent",
		})
	}

	// Update tip with Stripe payment intent ID
	paymentIntentID := pi.ID
	h.db.DB.Model(&tip).Update("stripe_payment_intent_id", paymentIntentID)

	log.Printf("[TIP] ✅ SUCCESS: Created tip %s: $%.2f from %s to %s", tipID, req.Amount, user.Username, recipient.Username)
	log.Printf("[TIP] ===== CreateTipIntent END =====")

	return c.JSON(TipResponse{
		Success:      true,
		TipID:        tipID.String(),
		ClientSecret: pi.ClientSecret,
	})
}

// HandleTipWebhook processes Stripe webhook events for tips
func (h *StripeHandler) HandleTipWebhook(paymentIntent *stripe.PaymentIntent) error {
	tipID, ok := paymentIntent.Metadata["tip_id"]
	if !ok {
		return fmt.Errorf("tip_id not found in metadata")
	}

	tipUUID, err := uuid.Parse(tipID)
	if err != nil {
		return fmt.Errorf("invalid tip_id: %v", err)
	}

	var status string
	switch paymentIntent.Status {
	case stripe.PaymentIntentStatusSucceeded:
		status = models.TipStatusSucceeded

		// Create notification for recipient
		senderIDStr := paymentIntent.Metadata["sender_id"]
		recipientIDStr := paymentIntent.Metadata["recipient_id"]

		if senderIDStr != "" && recipientIDStr != "" {
			senderID, _ := uuid.Parse(senderIDStr)
			recipientID, _ := uuid.Parse(recipientIDStr)

			// Get tip details including message
			var tip models.Tip
			err = h.db.DB.Where("id = ?", tipUUID).First(&tip).Error

			if err == nil {
				// Create notification for tip
				notification := models.Notification{
					ID:         uuid.New(),
					UserID:     recipientID,
					Type:       "tip",
					FromUserID: &senderID,
					TipID:      &tipUUID,
					CreatedAt:  time.Now(),
				}

				if err := h.db.DB.Create(&notification).Error; err != nil {
					log.Printf("[HandleTipWebhook] Error creating notification: %v", err)
				} else {
					log.Printf("[HandleTipWebhook] Created tip notification for user %s", recipientID)
				}
			}
		}

	case stripe.PaymentIntentStatusCanceled,
		stripe.PaymentIntentStatusRequiresPaymentMethod:
		status = models.TipStatusFailed

	default:
		// Payment still processing
		return nil
	}

	// Update tip status
	chargeID := ""
	if paymentIntent.LatestCharge != nil {
		chargeID = paymentIntent.LatestCharge.ID
	}

	updates := map[string]interface{}{
		"status":     status,
		"updated_at": time.Now(),
	}
	if chargeID != "" {
		updates["stripe_charge_id"] = chargeID
	}

	if err := h.db.DB.Model(&models.Tip{}).Where("id = ?", tipUUID).Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update tip status: %v", err)
	}

	log.Printf("[HandleTipWebhook] Updated tip %s status to %s", tipID, status)
	return nil
}

// GetUserTips returns tips sent or received by a user
func (h *StripeHandler) GetUserTips(c *fiber.Ctx) error {
	// Get authenticated user
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userUUID := userID.(uuid.UUID)

	// Query for tips sent and received
	var tips []models.Tip
	if err := h.db.DB.Where("sender_id = ? OR recipient_id = ?", userUUID, userUUID).
		Order("created_at DESC").
		Limit(50).
		Find(&tips).Error; err != nil {
		log.Printf("[GetUserTips] Query error: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch tips",
		})
	}

	return c.JSON(fiber.Map{
		"tips": tips,
	})
}
