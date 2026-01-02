package models

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// SellerVerification представляет заявку на верификацию продавца
type SellerVerification struct {
	ID     uuid.UUID `db:"id" json:"id"`
	UserID uuid.UUID `db:"user_id" json:"user_id"`
	Status string    `db:"status" json:"status"` // pending, approved, rejected, resubmitted

	// Документы (URLs в S3 или локальное хранилище)
	PassportDocumentURL *string `db:"passport_document_url" json:"passport_document_url,omitempty"`
	TaxIDDocumentURL    *string `db:"tax_id_document_url" json:"tax_id_document_url,omitempty"`
	BankStatementURL    *string `db:"bank_statement_url" json:"bank_statement_url,omitempty"`
	SelfiePhotoURL      *string `db:"selfie_photo_url" json:"selfie_photo_url,omitempty"`
	BusinessLicenseURL  *string `db:"business_license_url" json:"business_license_url,omitempty"`

	// Личная информация
	FullLegalName string     `db:"full_legal_name" json:"full_legal_name"`
	TaxIDNumber   *string    `db:"tax_id_number" json:"tax_id_number,omitempty"`
	DateOfBirth   *time.Time `db:"date_of_birth" json:"date_of_birth,omitempty"`
	Country       *string    `db:"country" json:"country,omitempty"`
	City          *string    `db:"city" json:"city,omitempty"`
	Address       *string    `db:"address" json:"address,omitempty"`
	PostalCode    *string    `db:"postal_code" json:"postal_code,omitempty"`

	// Банковская информация (JSONB)
	BankAccountInfo BankAccountInfo `db:"bank_account_info" json:"bank_account_info,omitempty"`

	// Тип бизнеса
	BusinessType              string  `db:"business_type" json:"business_type"` // individual, company
	CompanyName               *string `db:"company_name" json:"company_name,omitempty"`
	CompanyRegistrationNumber *string `db:"company_registration_number" json:"company_registration_number,omitempty"`

	// Admin review
	ReviewedBy      *uuid.UUID `db:"reviewed_by" json:"reviewed_by,omitempty"`
	ReviewedAt      *time.Time `db:"reviewed_at" json:"reviewed_at,omitempty"`
	RejectionReason *string    `db:"rejection_reason" json:"rejection_reason,omitempty"`
	AdminNotes      *string    `db:"admin_notes" json:"admin_notes,omitempty"`

	// Timestamps
	SubmittedAt time.Time `db:"submitted_at" json:"submitted_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
}

// BankAccountInfo представляет банковскую информацию (хранится как JSONB)
type BankAccountInfo map[string]interface{}

// Value реализует driver.Valuer для сохранения в БД как JSONB
func (b BankAccountInfo) Value() (driver.Value, error) {
	if b == nil {
		return nil, nil
	}
	return json.Marshal(b)
}

// Scan реализует sql.Scanner для чтения из БД
func (b *BankAccountInfo) Scan(value interface{}) error {
	if value == nil {
		*b = nil
		return nil
	}

	bytes, ok := value.([]byte)
	if !ok {
		return nil
	}

	return json.Unmarshal(bytes, b)
}

// SellerVerificationWithUser объединяет данные верификации с информацией о пользователе
type SellerVerificationWithUser struct {
	SellerVerification
	Username    string  `db:"username" json:"username"`
	DisplayName string  `db:"display_name" json:"display_name"`
	Email       string  `db:"email" json:"email"`
	AvatarURL   *string `db:"avatar_url" json:"avatar_url,omitempty"`

	// Admin info (если reviewed_by не null)
	ReviewerUsername    *string `db:"reviewer_username" json:"reviewer_username,omitempty"`
	ReviewerDisplayName *string `db:"reviewer_display_name" json:"reviewer_display_name,omitempty"`
}

// Константы для статусов верификации
const (
	VerificationStatusPending     = "pending"
	VerificationStatusApproved    = "approved"
	VerificationStatusRejected    = "rejected"
	VerificationStatusResubmitted = "resubmitted"
)

// Константы для типов бизнеса
const (
	BusinessTypeIndividual = "individual"
	BusinessTypeCompany    = "company"
)
