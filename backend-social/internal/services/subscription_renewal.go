package services

import (
	"context"
	"fmt"
	"log"
	"time"

	"custom-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// SubscriptionRenewalService handles automatic subscription renewals
type SubscriptionRenewalService struct {
	db *gorm.DB
}

// NewSubscriptionRenewalService creates a new subscription renewal service
func NewSubscriptionRenewalService(db *gorm.DB) *SubscriptionRenewalService {
	return &SubscriptionRenewalService{
		db: db,
	}
}

// Start begins the subscription renewal background job
func (s *SubscriptionRenewalService) Start(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour) // Check every hour
	defer ticker.Stop()

	log.Println("[SubscriptionRenewal] Service started - checking every 1 hour")

	// Run immediately on startup
	s.processRenewals(ctx)

	for {
		select {
		case <-ctx.Done():
			log.Println("[SubscriptionRenewal] Service stopped")
			return
		case <-ticker.C:
			s.processRenewals(ctx)
		}
	}
}

// processRenewals checks and processes subscriptions that need renewal
func (s *SubscriptionRenewalService) processRenewals(ctx context.Context) {
	log.Println("[SubscriptionRenewal] Starting renewal check...")

	// Find subscriptions that are active and past their current_period_end
	var expiredSubscriptions []models.Subscription

	now := time.Now()
	result := s.db.Where("status = ? AND current_period_end < ?", "active", now).
		Preload("Subscriber").
		Preload("Creator").
		Find(&expiredSubscriptions)

	if result.Error != nil {
		log.Printf("[SubscriptionRenewal] Error fetching expired subscriptions: %v", result.Error)
		return
	}

	if len(expiredSubscriptions) == 0 {
		log.Println("[SubscriptionRenewal] No expired subscriptions found")
		return
	}

	log.Printf("[SubscriptionRenewal] Found %d expired subscriptions to process", len(expiredSubscriptions))

	for _, sub := range expiredSubscriptions {
		if err := s.processSubscriptionRenewal(ctx, &sub); err != nil {
			log.Printf("[SubscriptionRenewal] Failed to renew subscription %s: %v", sub.ID, err)
		}
	}

	log.Println("[SubscriptionRenewal] Renewal check completed")
}

// processSubscriptionRenewal attempts to renew a single subscription
func (s *SubscriptionRenewalService) processSubscriptionRenewal(ctx context.Context, sub *models.Subscription) error {
	log.Printf("[SubscriptionRenewal] Processing subscription %s (Subscriber: %s, Creator: %s)",
		sub.ID, sub.SubscriberID, sub.CreatorID)

	// Check if auto-renewal is enabled
	if !sub.AutoRenew {
		log.Printf("[SubscriptionRenewal] Subscription %s has auto-renew disabled, marking as expired", sub.ID)
		return s.markSubscriptionExpired(sub)
	}

	// Attempt to charge the user for renewal
	if err := s.chargeSubscriptionRenewal(ctx, sub); err != nil {
		log.Printf("[SubscriptionRenewal] Failed to charge subscription %s: %v", sub.ID, err)

		// Mark subscription as failed after 3 attempts
		if sub.RenewalAttempts >= 2 {
			log.Printf("[SubscriptionRenewal] Subscription %s exceeded retry limit, marking as failed", sub.ID)
			return s.markSubscriptionFailed(sub, err.Error())
		}

		// Increment retry counter
		return s.incrementRenewalAttempt(sub)
	}

	// Successfully renewed
	log.Printf("[SubscriptionRenewal] Successfully renewed subscription %s", sub.ID)
	return s.markSubscriptionRenewed(sub)
}

// chargeSubscriptionRenewal charges the user for subscription renewal
func (s *SubscriptionRenewalService) chargeSubscriptionRenewal(ctx context.Context, sub *models.Subscription) error {
	// Get user's default payment method
	var paymentMethod models.PaymentMethod
	result := s.db.Where("user_id = ? AND is_default = ?", sub.SubscriberID, true).First(&paymentMethod)
	if result.Error != nil {
		return fmt.Errorf("no default payment method found: %w", result.Error)
	}

	// In a real implementation, you would:
	// 1. Create a Stripe PaymentIntent with the saved payment method
	// 2. Confirm the payment
	// 3. Handle the result

	// For now, we'll just log and mark as successful
	log.Printf("[SubscriptionRenewal] Would charge payment method %s for subscription %s",
		paymentMethod.StripePaymentMethodID, sub.ID)

	return nil
}

// markSubscriptionExpired marks a subscription as expired
func (s *SubscriptionRenewalService) markSubscriptionExpired(sub *models.Subscription) error {
	sub.Status = "expired"
	now := time.Now()
	sub.UpdatedAt = &now

	if err := s.db.Save(sub).Error; err != nil {
		return fmt.Errorf("failed to mark subscription as expired: %w", err)
	}

	log.Printf("[SubscriptionRenewal] Marked subscription %s as expired", sub.ID)
	return nil
}

// markSubscriptionFailed marks a subscription as failed
func (s *SubscriptionRenewalService) markSubscriptionFailed(sub *models.Subscription, reason string) error {
	sub.Status = "failed"
	sub.CancellationReason = &reason
	now := time.Now()
	sub.UpdatedAt = &now

	if err := s.db.Save(sub).Error; err != nil {
		return fmt.Errorf("failed to mark subscription as failed: %w", err)
	}

	log.Printf("[SubscriptionRenewal] Marked subscription %s as failed: %s", sub.ID, reason)
	return nil
}

// incrementRenewalAttempt increments the renewal attempt counter
func (s *SubscriptionRenewalService) incrementRenewalAttempt(sub *models.Subscription) error {
	sub.RenewalAttempts++
	now := time.Now()
	sub.UpdatedAt = &now

	if err := s.db.Save(sub).Error; err != nil {
		return fmt.Errorf("failed to increment renewal attempts: %w", err)
	}

	log.Printf("[SubscriptionRenewal] Incremented renewal attempts for subscription %s (now: %d)",
		sub.ID, sub.RenewalAttempts)
	return nil
}

// markSubscriptionRenewed marks a subscription as successfully renewed
func (s *SubscriptionRenewalService) markSubscriptionRenewed(sub *models.Subscription) error {
	// Extend subscription by one month
	newStart := sub.CurrentPeriodEnd
	sub.CurrentPeriodStart = &newStart
	sub.CurrentPeriodEnd = sub.CurrentPeriodEnd.AddDate(0, 1, 0) // Add 1 month
	sub.RenewalAttempts = 0
	now := time.Now()
	sub.UpdatedAt = &now

	if err := s.db.Save(sub).Error; err != nil {
		return fmt.Errorf("failed to renew subscription: %w", err)
	}

	// Create payment history record for the renewal
	paymentHistory := &models.PaymentHistory{
		ID:              uuid.New(),
		UserID:          sub.SubscriberID,
		RecipientID:     sub.CreatorID,
		AmountCents:     *sub.PriceCents,
		Type:            "subscription",
		Status:          "completed",
		StripePaymentID: "", // Would be set in real Stripe charge
		Description:     "Monthly subscription renewal",
		CreatedAt:       time.Now(),
		ProcessedAt:     &now,
	}

	if err := s.db.Create(paymentHistory).Error; err != nil {
		log.Printf("[SubscriptionRenewal] Warning: Failed to create payment history record: %v", err)
		// Don't fail the renewal if payment history creation fails
	}

	log.Printf("[SubscriptionRenewal] Successfully renewed subscription %s until %s",
		sub.ID, sub.CurrentPeriodEnd.Format("2006-01-02"))

	return nil
}

// GetUpcomingRenewals returns subscriptions that will renew within the next N days
func (s *SubscriptionRenewalService) GetUpcomingRenewals(days int) ([]models.Subscription, error) {
	var subscriptions []models.Subscription

	futureDate := time.Now().AddDate(0, 0, days)
	result := s.db.Where("status = ? AND current_period_end BETWEEN ? AND ? AND auto_renew = ?",
		"active", time.Now(), futureDate, true).
		Preload("Subscriber").
		Preload("Creator").
		Find(&subscriptions)

	if result.Error != nil {
		return nil, fmt.Errorf("failed to fetch upcoming renewals: %w", result.Error)
	}

	return subscriptions, nil
}

// CancelSubscription cancels a subscription and prevents auto-renewal
func (s *SubscriptionRenewalService) CancelSubscription(subscriptionID uuid.UUID, reason string) error {
	var sub models.Subscription
	if err := s.db.First(&sub, subscriptionID).Error; err != nil {
		return fmt.Errorf("subscription not found: %w", err)
	}

	sub.AutoRenew = false
	sub.Status = "cancelled"
	sub.CancellationReason = &reason
	now := time.Now()
	sub.UpdatedAt = &now
	sub.CancelledAt = &now

	if err := s.db.Save(&sub).Error; err != nil {
		return fmt.Errorf("failed to cancel subscription: %w", err)
	}

	log.Printf("[SubscriptionRenewal] Cancelled subscription %s: %s", subscriptionID, reason)
	return nil
}
