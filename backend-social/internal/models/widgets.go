package models

import (
	"time"

	"github.com/google/uuid"
)

// News - новости для виджета (управляются через админку)
type News struct {
	ID          uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Title       string    `gorm:"type:varchar(255);not null" json:"title"`
	Description string    `gorm:"type:text" json:"description"`
	Content     string    `gorm:"type:text" json:"content,omitempty"` // Полный текст новости
	URL         string    `gorm:"type:text" json:"url,omitempty"`     // Внешняя ссылка (опционально)
	ImageURL    string    `gorm:"type:text" json:"image_url,omitempty"`
	Category    string    `gorm:"type:varchar(50);index" json:"category"` // crypto, stocks, market
	Source      string    `gorm:"type:varchar(100)" json:"source"`
	Status      string    `gorm:"type:varchar(20);default:'draft';index" json:"status"` // draft, published
	CreatedBy   uuid.UUID `gorm:"type:uuid;not null" json:"created_by"`
	IsActive    bool      `gorm:"default:true;index" json:"is_active"`
	PublishedAt time.Time `gorm:"index" json:"published_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	// Relationships
	Creator User `gorm:"foreignKey:CreatedBy;constraint:OnDelete:CASCADE" json:"creator,omitempty"`
}

func (News) TableName() string {
	return "news"
}

// Report - unified content reporting system (posts, comments, users)
type Report struct {
	ID             uuid.UUID  `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	ReporterUserID uuid.UUID  `gorm:"type:uuid;not null;index" json:"reporter_user_id"`
	TargetType     string     `gorm:"type:text;not null" json:"target_type"` // 'post', 'comment', 'user'
	TargetID       uuid.UUID  `gorm:"type:uuid;not null" json:"target_id"`
	ReasonCode     string     `gorm:"type:text;not null" json:"reason_code"` // spam, scam, harassment, hate, nudity, violence, copyright, other
	ReasonText     string     `gorm:"type:text" json:"reason_text,omitempty"`
	Status         string     `gorm:"type:text;not null;default:'pending'" json:"status"` // pending, reviewed, dismissed, action_taken
	ResolvedBy     *uuid.UUID `gorm:"type:uuid" json:"resolved_by,omitempty"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
	ResolutionNote string     `gorm:"type:text" json:"resolution_note,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Relationships
	Reporter User  `gorm:"foreignKey:ReporterUserID;constraint:OnDelete:CASCADE" json:"reporter,omitempty"`
	Resolver *User `gorm:"foreignKey:ResolvedBy;constraint:OnDelete:SET NULL" json:"resolver,omitempty"`
	Post     *Post `gorm:"foreignKey:TargetID;constraint:OnDelete:CASCADE" json:"post,omitempty"` // Only populated when target_type='post'
}

func (Report) TableName() string {
	return "reports"
}

// PostReport - alias for backward compatibility with admin.go
type PostReport = Report

// PinnedPost - закрепленные посты (один пост на пользователя)
type PinnedPost struct {
	ID        uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;uniqueIndex" json:"user_id"`
	PostID    uuid.UUID `gorm:"type:uuid;not null" json:"post_id"`
	CreatedAt time.Time `json:"created_at"`

	// Relationships
	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"user,omitempty"`
	Post Post `gorm:"foreignKey:PostID;constraint:OnDelete:CASCADE" json:"post,omitempty"`
}

func (PinnedPost) TableName() string {
	return "pinned_posts"
}

// ExploreCollection - коллекции для страницы Explore
type ExploreCollection struct {
	ID           uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Title        string    `gorm:"type:varchar(255);not null" json:"title"`
	Description  string    `gorm:"type:text;not null" json:"description"`
	Accent       string    `gorm:"type:varchar(100);not null" json:"accent"` // CSS gradient class
	Topics       []string  `gorm:"type:text[];not null" json:"topics"`       // Array of topic tags
	DisplayOrder int       `gorm:"default:0;index" json:"display_order"`
	IsActive     bool      `gorm:"default:true;index" json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (ExploreCollection) TableName() string {
	return "explore_collections"
}

// ExploreStory - истории для страницы Explore
type ExploreStory struct {
	ID           uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Category     string    `gorm:"type:varchar(100);not null;index" json:"category"`
	Title        string    `gorm:"type:varchar(500);not null" json:"title"`
	Summary      string    `gorm:"type:text;not null" json:"summary"`
	Author       string    `gorm:"type:varchar(255);not null" json:"author"` // Handle like @macroclub
	ReadTime     string    `gorm:"type:varchar(50);not null" json:"read_time"`
	Tags         []string  `gorm:"type:text[];not null" json:"tags"` // Array of tags
	DisplayOrder int       `gorm:"default:0;index" json:"display_order"`
	IsActive     bool      `gorm:"default:true;index" json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (ExploreStory) TableName() string {
	return "explore_stories"
}
