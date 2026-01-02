package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PostUpdate represents a timeline update for a post (TradingView-style)
type PostUpdate struct {
	ID         uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	PostID     uuid.UUID `gorm:"type:uuid;not null;index:idx_post_updates" json:"postId"`
	UserID     uuid.UUID `gorm:"type:uuid;not null" json:"userId"`
	Title      string    `gorm:"type:text;not null" json:"title"`
	Content    *string   `gorm:"type:text" json:"content,omitempty"`
	UpdateType string    `gorm:"type:text;default:'status'" json:"updateType"`
	CreatedAt  time.Time `gorm:"index" json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`

	// Relations
	Post  Post    `gorm:"foreignKey:PostID;constraint:OnDelete:CASCADE" json:"-"`
	User  User    `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"user,omitempty"`
	Media []Media `gorm:"foreignKey:UpdateID" json:"media,omitempty"`
}

func (PostUpdate) TableName() string {
	return "post_updates"
}

func (pu *PostUpdate) BeforeCreate(tx *gorm.DB) error {
	if pu.ID == uuid.Nil {
		pu.ID = uuid.New()
	}
	return nil
}

// PostUpdateDTO is the response format for API
type PostUpdateDTO struct {
	ID         uuid.UUID  `json:"id"`
	PostID     uuid.UUID  `json:"postId"`
	UserID     uuid.UUID  `json:"userId"`
	Title      string     `json:"title"`
	Content    *string    `json:"content,omitempty"`
	UpdateType string     `json:"updateType"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	User       PublicUser `json:"user,omitempty"`
	Media      []MediaDTO `json:"media,omitempty"`
}

// ToDTO converts PostUpdate to PostUpdateDTO
func (pu *PostUpdate) ToDTO() PostUpdateDTO {
	dto := PostUpdateDTO{
		ID:         pu.ID,
		PostID:     pu.PostID,
		UserID:     pu.UserID,
		Title:      pu.Title,
		Content:    pu.Content,
		UpdateType: pu.UpdateType,
		CreatedAt:  pu.CreatedAt,
		UpdatedAt:  pu.UpdatedAt,
	}

	// Include user info if available
	if pu.User.ID != uuid.Nil {
		dto.User = PublicUser{
			ID:             pu.User.ID,
			Username:       pu.User.Username,
			DisplayName:    pu.User.DisplayName,
			AvatarURL:      pu.User.AvatarURL,
			Verified:       pu.User.Verified,
			Bio:            pu.User.Bio,
			FollowersCount: pu.User.FollowersCount,
			FollowingCount: pu.User.FollowingCount,
		}
	}

	// Include media if available
	if len(pu.Media) > 0 {
		mediaDTOs := make([]MediaDTO, len(pu.Media))
		for i, media := range pu.Media {
			mediaDTOs[i] = media.ToDTO()
		}
		dto.Media = mediaDTOs
	}

	return dto
}
