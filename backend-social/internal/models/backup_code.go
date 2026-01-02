package models

import (
	"time"

	"github.com/google/uuid"
)

// BackupCode represents a TOTP backup recovery code
// Backup codes are one-time use codes that can be used to access account
// when the user loses access to their authenticator app
type BackupCode struct {
	ID        uuid.UUID  `gorm:"type:uuid;primary_key;default:uuid_generate_v4()" json:"id"`
	UserID    uuid.UUID  `gorm:"type:uuid;not null;index" json:"user_id"`
	CodeHash  string     `gorm:"type:varchar(255);not null" json:"-"` // Never expose hash in JSON
	IsUsed    bool       `gorm:"not null;default:false;index" json:"is_used"`
	UsedAt    *time.Time `gorm:"type:timestamp" json:"used_at,omitempty"`
	CreatedAt time.Time  `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`

	// Relations
	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"-"`
}

// TableName specifies the table name for BackupCode model
func (BackupCode) TableName() string {
	return "backup_codes"
}
