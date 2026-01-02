package models

import (
	"time"

	"github.com/google/uuid"
)

// PaymentMethod represents a tokenized payment method stored in Stripe
// IMPORTANT: This model stores ONLY Stripe PaymentMethod IDs (tokens like pm_xxx)
// We NEVER store actual card numbers, CVV, or sensitive card data
// All card data is securely stored on Stripe's PCI-compliant servers
type PaymentMethod struct {
	ID                    uuid.UUID `json:"id" gorm:"type:uuid;primary_key;default:gen_random_uuid()" db:"id"`
	UserID                uuid.UUID `json:"user_id" gorm:"type:uuid;not null;index" db:"user_id"`
	StripePaymentMethodID string    `json:"stripe_payment_method_id" gorm:"type:varchar(255);unique;not null" db:"stripe_payment_method_id"`

	// Safe card display information (PCI-compliant to store)
	CardBrand    *string `json:"card_brand,omitempty" gorm:"type:varchar(50)" db:"card_brand"`   // visa, mastercard, amex, etc.
	CardLast4    *string `json:"card_last4,omitempty" gorm:"type:varchar(4)" db:"card_last4"`    // last 4 digits only
	CardExpMonth *int    `json:"card_exp_month,omitempty" gorm:"type:int" db:"card_exp_month"`   // expiration month
	CardExpYear  *int    `json:"card_exp_year,omitempty" gorm:"type:int" db:"card_exp_year"`     // expiration year

	// Card metadata
	CardFunding *string `json:"card_funding,omitempty" gorm:"type:varchar(50)" db:"card_funding"` // credit, debit, prepaid
	CardCountry *string `json:"card_country,omitempty" gorm:"type:varchar(2)" db:"card_country"`  // ISO country code

	// Default payment method flag
	IsDefault bool `json:"is_default" gorm:"not null;default:false" db:"is_default"`

	// Timestamps
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" gorm:"autoUpdateTime" db:"updated_at"`
}

// PaymentMethodResponse is the API response format for payment methods
type PaymentMethodResponse struct {
	ID                    uuid.UUID `json:"id"`
	StripePaymentMethodID string    `json:"stripePaymentMethodId"` // camelCase for frontend
	CardBrand             string    `json:"cardBrand"`             // camelCase for frontend
	CardLast4             string    `json:"cardLast4"`             // camelCase for frontend
	CardExpMonth          int       `json:"cardExpMonth"`          // camelCase for frontend
	CardExpYear           int       `json:"cardExpYear"`           // camelCase for frontend
	CardFunding           string    `json:"cardFunding"`           // camelCase for frontend
	CardCountry           string    `json:"cardCountry"`           // camelCase for frontend
	IsDefault             bool      `json:"isDefault"`             // camelCase for frontend
	CreatedAt             time.Time `json:"createdAt"`             // camelCase for frontend
}

// ToResponse converts a PaymentMethod to a PaymentMethodResponse
func (pm *PaymentMethod) ToResponse() PaymentMethodResponse {
	response := PaymentMethodResponse{
		ID:                    pm.ID,
		StripePaymentMethodID: pm.StripePaymentMethodID,
		IsDefault:             pm.IsDefault,
		CreatedAt:             pm.CreatedAt,
	}

	if pm.CardBrand != nil {
		response.CardBrand = *pm.CardBrand
	}
	if pm.CardLast4 != nil {
		response.CardLast4 = *pm.CardLast4
	}
	if pm.CardExpMonth != nil {
		response.CardExpMonth = *pm.CardExpMonth
	}
	if pm.CardExpYear != nil {
		response.CardExpYear = *pm.CardExpYear
	}
	if pm.CardFunding != nil {
		response.CardFunding = *pm.CardFunding
	}
	if pm.CardCountry != nil {
		response.CardCountry = *pm.CardCountry
	}

	return response
}

// CreatePaymentMethodRequest represents the request to save a new payment method
type CreatePaymentMethodRequest struct {
	StripePaymentMethodID string `json:"stripe_payment_method_id" validate:"required"`
	SetAsDefault          bool   `json:"set_as_default"`
}

// SetupIntentRequest represents the request to create a Setup Intent
type SetupIntentRequest struct {
	// No parameters needed for basic setup intent creation
}

// SetupIntentResponse represents the response for Setup Intent creation
type SetupIntentResponse struct {
	ClientSecret string `json:"client_secret"`
}
