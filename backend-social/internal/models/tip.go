package models

import (
	"time"

	"github.com/google/uuid"
)

type Tip struct {
	ID                    uuid.UUID  `db:"id" json:"id"`
	SenderID              uuid.UUID  `db:"sender_id" json:"sender_id"`
	RecipientID           uuid.UUID  `db:"recipient_id" json:"recipient_id"`
	AmountCents           int        `db:"amount_cents" json:"amount_cents"`
	Message               *string    `db:"message" json:"message,omitempty"`
	StripePaymentIntentID *string    `db:"stripe_payment_intent_id" json:"stripe_payment_intent_id,omitempty"`
	StripeChargeID        *string    `db:"stripe_charge_id" json:"stripe_charge_id,omitempty"`
	PaymentMethodID       *uuid.UUID `db:"payment_method_id" json:"payment_method_id,omitempty"`
	Status                string     `db:"status" json:"status"`
	CreatedAt             time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt             time.Time  `db:"updated_at" json:"updated_at"`
}

type TipWithUsers struct {
	Tip
	SenderUsername       string  `db:"sender_username" json:"sender_username"`
	SenderDisplayName    string  `db:"sender_display_name" json:"sender_display_name"`
	SenderAvatarURL      *string `db:"sender_avatar_url" json:"sender_avatar_url,omitempty"`
	RecipientUsername    string  `db:"recipient_username" json:"recipient_username"`
	RecipientDisplayName string  `db:"recipient_display_name" json:"recipient_display_name"`
}

const (
	TipStatusPending   = "pending"
	TipStatusSucceeded = "succeeded"
	TipStatusFailed    = "failed"
	TipStatusRefunded  = "refunded"
)
