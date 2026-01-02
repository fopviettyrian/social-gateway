package api

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/storage"
	"custom-backend/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type PostsHandler struct {
	db                  *database.Database
	notificationService *services.NotificationService
	s3Storage           *storage.S3Storage
	uploadDir           string
	useS3               bool
}

func NewPostsHandler(db *database.Database, notificationService *services.NotificationService) *PostsHandler {
	// Check if S3 should be used
	useS3 := os.Getenv("USE_S3_STORAGE") != "false" // Default to true

	var s3Storage *storage.S3Storage
	var err error

	if useS3 {
		s3Storage, err = storage.NewS3Storage()
		if err != nil {
			fmt.Printf("⚠️  [PostsHandler] Failed to initialize S3 storage: %v\n", err)
			fmt.Printf("⚠️  [PostsHandler] Falling back to local filesystem storage\n")
			useS3 = false
		} else {
			fmt.Printf("✅ [PostsHandler] Media storage: S3 + CloudFront enabled\n")
		}
	} else {
		fmt.Printf("📁 [PostsHandler] Media storage: Local filesystem (development mode)\n")
	}

	// Определяем путь хранения для временных файлов (даже при S3)
	uploadDir := os.Getenv("STORAGE_PATH")
	if uploadDir == "" {
		uploadDir = "./storage/media"
	} else {
		uploadDir = filepath.Join(uploadDir, "media")
	}

	return &PostsHandler{
		db:                  db,
		notificationService: notificationService,
		s3Storage:           s3Storage,
		uploadDir:           uploadDir,
		useS3:               useS3,
	}
}

// CropRectReq represents crop rectangle from frontend
type CropRectReq struct {
	X    int `json:"x"`
	Y    int `json:"y"`
	W    int `json:"w"`
	H    int `json:"h"`
	SrcW int `json:"src_w"`
	SrcH int `json:"src_h"`
}

// CreatePostRequest - запрос на создание поста
type CreatePostRequest struct {
	Title        string                 `json:"title"`
	Content      string                 `json:"content" validate:"required,min=1,max=50000"`
	Metadata     map[string]interface{} `json:"metadata"`
	MediaIDs     []string               `json:"mediaIds"`
	ReplyToID    *string                `json:"replyToId,omitempty"`   // ID поста, на который отвечаем (camelCase)
	ReplyToIDAlt *string                `json:"reply_to_id,omitempty"` // Обратная совместимость (snake_case)
	NewsID       *string                `json:"newsId,omitempty"`      // ID news article for comments (camelCase)
	NewsIDAlt    *string                `json:"news_id,omitempty"`     // Обратная совместимость (snake_case)
	Visibility   string                 `json:"visibility"`            // public, followers, private

	// Premium Content (Phase 2)
	IsPremium   bool   `json:"isPremium"`   // Is this premium content
	PriceCents  int    `json:"priceCents"`  // Price in cents
	PreviewText string `json:"previewText"` // Preview for non-subscribers
	Category    string `json:"category"`    // Content category
	Tags        string `json:"tags"`        // Comma-separated tags

	// Access Control (Phase 3)
	AccessLevel string `json:"accessLevel"` // free, pay-per-post, subscribers-only, followers-only, premium
	ReplyPolicy string `json:"replyPolicy"` // everyone, following, verified, mentioned

	// User Mentions/Tags (Phase 4)
	TaggedUserIds []string `json:"taggedUserIds"` // IDs of users mentioned with @

	// Media Transforms (Phase 2: Edit functionality)
	MediaTransforms map[string]CropRectReq `json:"mediaTransforms"` // mediaID -> crop rect
}

// CreatePost создает новый пост с санитизацией контента и транзакциями
func (h *PostsHandler) CreatePost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)

	var req CreatePostRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// DEBUG: Логируем входящий запрос
	fmt.Printf("[CreatePost DEBUG] Request received:\n")
	fmt.Printf("  Content: %s\n", req.Content)
	fmt.Printf("  TaggedUserIds: %+v (length: %d)\n", req.TaggedUserIds, len(req.TaggedUserIds))
	fmt.Printf("  Metadata: %+v\n", req.Metadata)
	if codeBlocks, ok := req.Metadata["code_blocks"]; ok {
		fmt.Printf("  Code blocks found: %+v\n", codeBlocks)
	}

	// Санитизация контента
	sanitizedContent := utils.SanitizeUserInput(req.Content)
	if len(sanitizedContent) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Content is required",
		})
	}

	// ✅ FIX: Extract tags (@mentions and #hashtags) from content
	// This removes tags from content to avoid duplication
	cleanedContent, extractedTags := utils.ExtractTags(sanitizedContent)
	
	// Use cleaned content (without tags) for display
	if len(cleanedContent) == 0 {
		// If content only had tags, use original
		cleanedContent = sanitizedContent
	}
	
	fmt.Printf("[CreatePost] 🏷️  Extracted tags: %s\n", extractedTags)
	fmt.Printf("[CreatePost] 📝 Cleaned content: %s\n", cleanedContent)

	// Генерируем безопасный HTML из контента
	contentHTML := utils.SanitizeHTML(cleanedContent)

	// Определяем видимость (по умолчанию public)
	visibility := "public"
	if req.Visibility != "" {
		visibility = req.Visibility
	}

	// Создаем пост с транзакцией
	var fullPost models.Post
	err := h.db.DB.Transaction(func(tx *gorm.DB) error {
		// Определяем access_level (по умолчанию free)
		accessLevel := "free"
		if req.AccessLevel != "" {
			accessLevel = req.AccessLevel
		}

		// Преобразуем "paid" в "pay-per-post" для совместимости с БД
		// ВАЖНО: Делаем это ДО создания структуры post
		if accessLevel == "paid" || accessLevel == "pay-per-view" {
			accessLevel = "pay-per-post"
		}

		// Определяем reply_policy (по умолчанию everyone)
		replyPolicy := "everyone"
		if req.ReplyPolicy != "" {
			replyPolicy = req.ReplyPolicy
		}

		// Extract category from metadata if not provided as top-level field
		// Frontend sends category inside metadata object, backend expects it in both places
		category := req.Category
		if category == "" && req.Metadata != nil {
			if cat, ok := req.Metadata["category"].(string); ok {
				category = cat
				fmt.Printf("[CreatePost DEBUG] Extracted category from metadata: %s\n", category)
			}
		}

		// Создаем пост
		post := models.Post{
			ID:          uuid.New(),
			UserID:      userID,
			Title:       req.Title,
			Content:     cleanedContent,  // ✅ FIX: Use cleaned content (without tags)
			ContentHTML: contentHTML,
			Metadata:    req.Metadata,
			Visibility:  visibility,
			IsPremium:   req.IsPremium,
			PriceCents:  req.PriceCents,
			PreviewText: req.PreviewText,
			Category:    category,
			Tags:        extractedTags,  // ✅ FIX: Use extracted tags instead of req.Tags
			AccessLevel: accessLevel,
			ReplyPolicy: replyPolicy,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
		}

		// Валидация access_level ПОСЛЕ преобразования
		validAccessLevels := map[string]bool{
			"free":             true,
			"pay-per-post":     true,
			"subscribers-only": true,
			"followers-only":   true,
			"premium":          true,
		}

		if !validAccessLevels[post.AccessLevel] {
			return fmt.Errorf("invalid access_level: %s (original: %s)", post.AccessLevel, accessLevel)
		}

		// Валидация reply_policy
		validReplyPolicies := map[string]bool{
			"everyone":    true,
			"following":   true,
			"subscribers": true,
			"no-one":      true,
		}
		if !validReplyPolicies[post.ReplyPolicy] {
			return fmt.Errorf("invalid reply_policy: %s", post.ReplyPolicy)
		}

		// Валидация для pay-per-post
		if post.AccessLevel == "pay-per-post" {
			if post.PriceCents <= 0 {
				return fmt.Errorf("pay-per-post requires a price greater than 0")
			}
		}

		// Валидация премиум контента (legacy)
		if post.IsPremium {
			if post.PriceCents <= 0 {
				return fmt.Errorf("premium content requires a price")
			}
			if post.PreviewText == "" {
				// Генерируем preview из первых 100 символов
				post.PreviewText = utils.ExtractPreview(contentHTML, 100)
			}
		}

		// ========== ОБРАБОТКА NEWS COMMENTS ==========
		// Объединяем оба варианта news_id (camelCase и snake_case)
		var newsIDStr string
		if req.NewsID != nil && *req.NewsID != "" {
			newsIDStr = *req.NewsID
			fmt.Printf("[CreatePost DEBUG] Using newsId (camelCase): %s\n", newsIDStr)
		} else if req.NewsIDAlt != nil && *req.NewsIDAlt != "" {
			newsIDStr = *req.NewsIDAlt
			fmt.Printf("[CreatePost DEBUG] Using news_id (snake_case): %s\n", newsIDStr)
		}

		// Если это комментарий к новости
		if newsIDStr != "" {
			fmt.Printf("[CreatePost DEBUG] Processing comment on news article: %s\n", newsIDStr)

			newsUUID, err := uuid.Parse(newsIDStr)
			if err != nil {
				fmt.Printf("[CreatePost ERROR] Invalid news_id format: %v\n", err)
				return fmt.Errorf("invalid news_id format: %w", err)
			}

			post.NewsID = &newsUUID

			// Проверяем существование news article
			var news models.News
			if err := tx.First(&news, newsUUID).Error; err != nil {
				fmt.Printf("[CreatePost ERROR] News article not found: %v\n", err)
				return fmt.Errorf("news article not found")
			}

			fmt.Printf("[CreatePost DEBUG] News article found: %s\n", news.ID)
		}

		// ========== ОБРАБОТКА КОММЕНТАРИЕВ ==========
		// Объединяем оба варианта reply_to_id (camelCase и snake_case)
		var replyIDStr string
		if req.ReplyToID != nil && *req.ReplyToID != "" {
			replyIDStr = *req.ReplyToID
			fmt.Printf("[CreatePost DEBUG] Using replyToId (camelCase): %s\n", replyIDStr)
		} else if req.ReplyToIDAlt != nil && *req.ReplyToIDAlt != "" {
			replyIDStr = *req.ReplyToIDAlt
			fmt.Printf("[CreatePost DEBUG] Using reply_to_id (snake_case): %s\n", replyIDStr)
		}

		// Если это ответ на другой пост (комментарий)
		if replyIDStr != "" {
			fmt.Printf("[CreatePost DEBUG] Processing reply to post: %s\n", replyIDStr)

			replyToUUID, err := uuid.Parse(replyIDStr)
			if err != nil {
				fmt.Printf("[CreatePost ERROR] Invalid reply_to_id format: %v\n", err)
				return fmt.Errorf("invalid reply_to_id format: %w", err)
			}

			post.ReplyToID = &replyToUUID

			// Проверяем существование родительского поста
			var parentPost models.Post
			if err := tx.First(&parentPost, replyToUUID).Error; err != nil {
				fmt.Printf("[CreatePost ERROR] Parent post not found: %v\n", err)
				return fmt.Errorf("parent post not found")
			}

			fmt.Printf("[CreatePost DEBUG] Parent post found: %s (author: %s)\n", parentPost.ID, parentPost.UserID)
			fmt.Printf("[CreatePost DEBUG] Current user: %s\n", userID)
			fmt.Printf("[CreatePost DEBUG] Parent post reply_policy: %s\n", parentPost.ReplyPolicy)

			// ========== ВАЛИДАЦИЯ REPLY POLICY ==========
			// Проверяем, может ли текущий пользователь ответить на этот пост
			if err := h.checkReplyPermission(tx, userID, parentPost); err != nil {
				fmt.Printf("[CreatePost ERROR] Reply permission denied: %v\n", err)
				return err
			}

			// Устанавливаем RootPostID: наследуем от родителя или устанавливаем родителя как root
			if parentPost.RootPostID != nil {
				// Родитель сам является комментарием - наследуем его root
				post.RootPostID = parentPost.RootPostID
				fmt.Printf("[CreatePost DEBUG] Inherited RootPostID from parent: %s\n", *post.RootPostID)
			} else {
				// Родитель - это оригинальный пост, он становится root
				post.RootPostID = &replyToUUID
				fmt.Printf("[CreatePost DEBUG] Set RootPostID to parent (original post): %s\n", replyToUUID)
			}

			// 🎯 RECURSIVE REPLY COUNT: Обновляем счетчик ответов для ВСЕХ постов в цепочке
			// 1. Обновляем прямого родителя (comment/post на который ответили)
			if err := tx.Model(&models.Post{}).Where("id = ?", replyToUUID).Update("replies_count", gorm.Expr("replies_count + 1")).Error; err != nil {
				fmt.Printf("[CreatePost ERROR] Failed to update parent replies_count: %v\n", err)
				return err
			}
			
			// 2. Если это reply to comment (не к root посту), также обновляем root post
			if post.RootPostID != nil && *post.RootPostID != replyToUUID {
				if err := tx.Model(&models.Post{}).Where("id = ?", *post.RootPostID).Update("replies_count", gorm.Expr("replies_count + 1")).Error; err != nil {
					fmt.Printf("[CreatePost ERROR] Failed to update root replies_count: %v\n", err)
					return err
				}
				fmt.Printf("[CreatePost DEBUG] ✅ Updated replies_count for both parent (%s) and root (%s)\n", replyToUUID, *post.RootPostID)
			} else {
				fmt.Printf("[CreatePost DEBUG] ✅ Updated replies_count for parent (%s) only (is root)\n", replyToUUID)
			}
		}

		// DEBUG: Логируем metadata перед сохранением
		fmt.Printf("[CreatePost DEBUG] Saving post with metadata: %+v\n", post.Metadata)

		// Создаем пост СНАЧАЛА (чтобы он существовал в БД)
		if err := tx.Create(&post).Error; err != nil {
			return err
		}

		// DEBUG: Логируем сохраненный пост
		fmt.Printf("[CreatePost DEBUG] Post saved with ID: %s\n", post.ID)
		fmt.Printf("[CreatePost DEBUG] Metadata after save: %+v\n", post.Metadata)

		// ========== ОБРАБОТКА TAGGED USERS (@ MENTIONS) ==========
		if len(req.TaggedUserIds) > 0 {
			fmt.Printf("[CreatePost DEBUG] Processing %d tagged users\n", len(req.TaggedUserIds))
			
			// Конвертируем string IDs в UUID
			var taggedUserUUIDs []uuid.UUID
			for _, idStr := range req.TaggedUserIds {
				if userUUID, err := uuid.Parse(idStr); err == nil {
					taggedUserUUIDs = append(taggedUserUUIDs, userUUID)
				} else {
					fmt.Printf("[CreatePost WARNING] Invalid tagged user ID: %s\n", idStr)
				}
			}

			if len(taggedUserUUIDs) > 0 {
				// Получаем usernames для tagged users
				var taggedUsers []models.User
				if err := tx.Where("id IN ?", taggedUserUUIDs).Find(&taggedUsers).Error; err != nil {
					fmt.Printf("[CreatePost ERROR] Failed to query tagged users: %v\n", err)
					return err
				}

				// Форматируем как "@username1,@username2,@username3"
				var usernames []string
				for _, user := range taggedUsers {
					usernames = append(usernames, "@"+user.Username)
				}
				
				if len(usernames) > 0 {
					post.Tags = strings.Join(usernames, ",")
					
					// Обновляем Tags в базе данных
					if err := tx.Model(&post).Update("tags", post.Tags).Error; err != nil {
						fmt.Printf("[CreatePost ERROR] Failed to update tags: %v\n", err)
						return err
					}
					
					fmt.Printf("[CreatePost DEBUG] ✅ Tags saved: %s\n", post.Tags)
				}
			}
		}

		// Если есть media IDs, связываем их с постом
		if len(req.MediaIDs) > 0 {
			for _, mediaIDStr := range req.MediaIDs {
				mediaID, err := uuid.Parse(mediaIDStr)
				if err != nil {
					return fmt.Errorf("invalid media ID format: %s", mediaIDStr)
				}

				// Проверяем что медиа принадлежит пользователю и имеет статус "ready"
				var media models.Media
				if err := tx.Where("id = ? AND user_id = ? AND status = ?", mediaID, userID, "ready").First(&media).Error; err != nil {
					if err == gorm.ErrRecordNotFound {
						return fmt.Errorf("media %s not found, not ready, or doesn't belong to you", mediaIDStr)
					}
					return fmt.Errorf("failed to verify media %s: %w", mediaIDStr, err)
				}

				// Обновляем post_id для медиа
				if err := tx.Model(&models.Media{}).Where("id = ?", mediaID).Update("post_id", post.ID).Error; err != nil {
					return err
				}

				// Применяем crop если передан transform для этого медиа
				if cropRect, hasCrop := req.MediaTransforms[mediaIDStr]; hasCrop && media.Type == "image" {
					if err := h.applyCropToMedia(tx, &media, cropRect); err != nil {
						// Логируем ошибку но не прерываем создание поста
						fmt.Printf("Failed to apply crop to media %s: %v\n", mediaID, err)
					}
				}
			}
		}

		// Загружаем полную информацию о посте с автором и медиа
		if err := tx.Preload("User").Preload("Media").First(&fullPost, post.ID).Error; err != nil {
			return err
		}

		// DEBUG: Логируем финальный пост
		fmt.Printf("[CreatePost DEBUG] Final post metadata: %+v\n", fullPost.Metadata)

		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create post: " + err.Error(),
		})
	}

	// Push reply notification via WebSocket (after transaction commit)
	if fullPost.ReplyToID != nil {
		var parentPost models.Post
		if err := h.db.DB.First(&parentPost, *fullPost.ReplyToID).Error; err == nil {
			if parentPost.UserID != userID {
				// Use NotificationService to push via WebSocket
				_, err := h.notificationService.CreateNotification(services.CreateNotificationParams{
					UserID:     parentPost.UserID,
					FromUserID: &userID,
					Type:       "reply",
					PostID:     &fullPost.ID,
				})
				if err != nil {
					fmt.Printf("[CreatePost] Warning: Failed to push reply notification via WebSocket: %v\n", err)
				}
			}
		}
	}

	// ========== SEND MENTION NOTIFICATIONS (@ TAGS) ==========
	// Send real-time notifications to all tagged users (after transaction commit)
	if len(req.TaggedUserIds) > 0 {
		fmt.Printf("[CreatePost DEBUG] Sending mention notifications to %d users\n", len(req.TaggedUserIds))
		
		for _, taggedUserIDStr := range req.TaggedUserIds {
			taggedUserUUID, err := uuid.Parse(taggedUserIDStr)
			if err != nil {
				fmt.Printf("[CreatePost WARNING] Invalid tagged user ID for notification: %s\n", taggedUserIDStr)
				continue
			}

			// Don't send notification if user tagged themselves
			if taggedUserUUID == userID {
				fmt.Printf("[CreatePost DEBUG] Skipping self-mention notification for user %s\n", userID)
				continue
			}

			// ✅ CHECK NOTIFICATION PREFERENCES: Respect user's mention notification settings
			var prefs struct {
				Mentions bool `gorm:"column:mentions"`
			}
			err = h.db.DB.Table("user_notification_preferences").
				Select("COALESCE(mentions, true) as mentions").
				Where("user_id = ?", taggedUserUUID).
				First(&prefs).Error
			
			if err != nil && err != gorm.ErrRecordNotFound {
				fmt.Printf("[CreatePost] Warning: Failed to check notification preferences for user %s: %v\n", taggedUserUUID, err)
				// Continue anyway - default to sending notification
			}
			
			if err == gorm.ErrRecordNotFound {
				// No preferences found - default to true (send notification)
				prefs.Mentions = true
				fmt.Printf("[CreatePost DEBUG] No notification preferences found for user %s - defaulting to enabled\n", taggedUserUUID)
			}
			
			if !prefs.Mentions {
				fmt.Printf("[CreatePost DEBUG] Skipping mention notification for user %s - mentions disabled in preferences\n", taggedUserUUID)
				continue
			}

			// Send mention notification via WebSocket
			_, err = h.notificationService.CreateNotification(services.CreateNotificationParams{
				UserID:     taggedUserUUID, // User who was tagged
				FromUserID: &userID,         // User who created the post
				Type:       "mention",       // Notification type
				PostID:     &fullPost.ID,    // Post where they were mentioned
			})

			if err != nil {
				fmt.Printf("[CreatePost] Warning: Failed to send mention notification to user %s: %v\n", taggedUserUUID, err)
			} else {
				fmt.Printf("[CreatePost] ✅ Mention notification sent to user %s via WebSocket\n", taggedUserUUID)
			}
		}
	}

	// Конвертируем в DTO для чистой JSON сериализации
	dto := toPostDTO(fullPost, userID)

	// 🔍 ДЕТАЛЬНОЕ ЛОГИРОВАНИЕ ПЕРЕД ОТПРАВКОЙ ОТВЕТА
	fmt.Printf("\n========== [CreatePost] ФИНАЛЬНЫЙ ОТВЕТ (DTO) ==========\n")
	fmt.Printf("Post ID: %s\n", dto.ID)
	fmt.Printf("DTO.AccessLevel: %s\n", dto.AccessLevel)
	fmt.Printf("DTO.PriceCents: %d\n", dto.PriceCents)
	fmt.Printf("DTO.ReplyPolicy: %s\n", dto.ReplyPolicy)

	// Сериализуем DTO в JSON чтобы увидеть что отправится клиенту
	jsonBytes, _ := json.Marshal(dto)
	fmt.Printf("\nDTO JSON который будет отправлен клиенту:\n%s\n", string(jsonBytes))
	fmt.Printf("========================================================\n\n")

	return c.Status(fiber.StatusCreated).JSON(dto)
}

// GetPost получает пост по ID
func (h *PostsHandler) GetPost(c *fiber.Ctx) error {
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	var post models.Post
	if err := h.db.DB.
		Where("is_deleted = ? OR is_deleted IS NULL", false).
		Preload("User").
		Preload("Media").
		First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// ✅ VALIDATION: News comments cannot be viewed as standalone posts
	if post.NewsID != nil {
		fmt.Printf("[GetPost] ❌ Attempted to view news comment as post: %s (news_id: %s)\n", postID, *post.NewsID)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "This is a comment on a news article, not a standalone post",
			"news_id": post.NewsID.String(),
			"message": "Please view this comment on the news article page",
		})
	}

	// ⭐ BLOCK CHECKING: Check if viewer is blocked by post author OR viewer blocked author
	// Exception: Post owner can always view their own posts
	// Exception: Unauthenticated users can view public posts (no userID in context)
	if userID, ok := c.Locals("userID").(uuid.UUID); ok {
		// User is authenticated - check block relationship
		if userID != post.UserID {
			// Not the post owner - check for bidirectional blocking
			var blockExists bool
			h.db.DB.Raw(`
				SELECT EXISTS(
					SELECT 1 FROM user_blocks 
					WHERE (blocker_id = ? AND blocked_id = ?)
					   OR (blocker_id = ? AND blocked_id = ?)
				)
			`, post.UserID, userID, userID, post.UserID).Scan(&blockExists)
			
			if blockExists {
				fmt.Printf("[GetPost] 🚫 Block detected: viewer=%s cannot view post=%s (author=%s)\n", 
					userID, postID, post.UserID)
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "You cannot view this post",
				})
			}
		}
	}

	// NOTE: View counting removed from GetPost - use ViewPost endpoint instead
	// This prevents double-counting views when both endpoints are called

	// Добавляем информацию о лайках текущего пользователя (если авторизован)
	userID, hasUserID := c.Locals("userID").(uuid.UUID)
	
	fmt.Printf("\n========== [GetPost] USER ENGAGEMENT CHECK ==========\n")
	fmt.Printf("Post ID: %s\n", post.ID)
	fmt.Printf("Has UserID in context: %v\n", hasUserID)
	if hasUserID {
		fmt.Printf("Current User ID: %s\n", userID)
		
		var like models.Like
		err := h.db.DB.Where("user_id = ? AND post_id = ?", userID, post.ID).First(&like).Error
		post.IsLiked = (err == nil)
		fmt.Printf("Like query: userID=%s, postID=%s, found=%v, error=%v\n", userID, post.ID, post.IsLiked, err)

		var retweet models.Retweet
		err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, post.ID).First(&retweet).Error
		post.IsRetweeted = (err == nil)
		fmt.Printf("Retweet query: userID=%s, postID=%s, found=%v, error=%v\n", userID, post.ID, post.IsRetweeted, err)

		var bookmark models.Bookmark
		err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, post.ID).First(&bookmark).Error
		post.IsBookmarked = (err == nil)
		fmt.Printf("Bookmark query: userID=%s, postID=%s, found=%v, error=%v\n", userID, post.ID, post.IsBookmarked, err)
		
		// Check follow status for followers-only content
		var follow models.Follow
		err = h.db.DB.Where("follower_id = ? AND following_id = ?", userID, post.UserID).First(&follow).Error
		post.IsFollower = (err == nil)
		fmt.Printf("Follow query: userID=%s, postAuthor=%s, isFollower=%v, error=%v\n", userID, post.UserID, post.IsFollower, err)
		
		fmt.Printf("Final engagement states: isLiked=%v, isRetweeted=%v, isBookmarked=%v, isFollower=%v\n", 
			post.IsLiked, post.IsRetweeted, post.IsBookmarked, post.IsFollower)
	} else {
		// ✅ CRITICAL FIX: Explicitly set to false for unauthenticated users
		// This ensures these fields are ALWAYS present in JSON response
		post.IsLiked = false
		post.IsRetweeted = false
		post.IsBookmarked = false
		post.IsFollower = false
		fmt.Printf("⚠️  No userID in context - user not authenticated\n")
		fmt.Printf("Setting all engagement states to false (explicit)\n")
	}
	fmt.Printf("====================================================\n\n")

	// 🔍 DEBUG LOG: Engagement data before toPostDTO conversion
	fmt.Printf("\n========== [GetPost] ENGAGEMENT DATA DEBUG ==========\n")
	fmt.Printf("Post ID: %s\n", post.ID)
	fmt.Printf("DB Counts: likes_count=%d, replies_count=%d, retweets_count=%d, views_count=%d, bookmark_count=%d\n",
		post.LikesCount, post.RepliesCount, post.RetweetsCount, post.ViewsCount, post.BookmarkCount)
	fmt.Printf("User States: is_liked=%v, is_retweeted=%v, is_bookmarked=%v\n",
		post.IsLiked, post.IsRetweeted, post.IsBookmarked)
	fmt.Printf("====================================================\n\n")

	// Конвертируем в DTO
	currentUserID := uuid.Nil
	if hasUserID {
		currentUserID = userID
	}
	dto := toPostDTO(post, currentUserID)
	return c.JSON(dto)
}

// ViewPost increments the view count for a post (unique per user)
// POST /api/posts/:id/view
func (h *PostsHandler) ViewPost(c *fiber.Ctx) error {
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Check if post exists
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Get user ID if authenticated (optional)
	var userIDPtr *uuid.UUID
	if userID, ok := c.Locals("userID").(uuid.UUID); ok {
		userIDPtr = &userID
	}

	// Get IP address for anonymous tracking
	ipAddress := c.IP()

	// Check if this user/IP has already viewed this post
	var existingView models.PostView
	query := h.db.DB.Where("post_id = ?", postID)
	
	if userIDPtr != nil {
		// For authenticated users: check by user_id
		query = query.Where("user_id = ?", userIDPtr)
	} else {
		// For anonymous users: check by IP address
		query = query.Where("ip_address = ? AND user_id IS NULL", ipAddress)
	}

	err = query.First(&existingView).Error
	
	if err == nil {
		// View already exists - don't increment
		fmt.Printf("[ViewPost] 👁️ View already counted for post %s (user: %v, IP: %s)\n", postID, userIDPtr, ipAddress)
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"message":    "View already counted",
			"viewsCount": post.ViewsCount,
			"isNew":      false,
		})
	}

	if err != gorm.ErrRecordNotFound {
		// Actual error (not just "not found")
		fmt.Printf("[ViewPost] Error checking existing view: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to check view status",
		})
	}

	// View doesn't exist yet - create it and increment counter
	postView := models.PostView{
		ID:        uuid.New(),
		UserID:    userIDPtr,
		PostID:    postID,
		IPAddress: ipAddress,
		CreatedAt: time.Now(),
	}

	if err := h.db.DB.Create(&postView).Error; err != nil {
		fmt.Printf("[ViewPost] Failed to create post view: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to record view",
		})
	}

	// Increment views_count by 1
	if err := h.db.DB.Model(&models.Post{}).
		Where("id = ?", postID).
		Update("views_count", gorm.Expr("views_count + 1")).Error; err != nil {
		fmt.Printf("[ViewPost] Failed to increment views_count: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to increment view count",
		})
	}

	fmt.Printf("[ViewPost] ✅ New view counted for post %s (user: %v, IP: %s, new count: %d)\n", 
		postID, userIDPtr, ipAddress, post.ViewsCount+1)
	
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message":    "View counted",
		"viewsCount": post.ViewsCount + 1,
		"isNew":      true,
	})
}

// UpdatePostRequest - request для обновления поста
type UpdatePostRequest struct {
	Title        *string                `json:"title,omitempty"`
	Content      *string                `json:"content,omitempty"`
	MediaIDs     *[]string              `json:"media_ids,omitempty"`     // snake_case (legacy) - pointer to detect empty array
	MediaIDsAlt  *[]string              `json:"mediaIds,omitempty"`      // camelCase (new frontend) - pointer to detect empty array
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
	ReplyPolicy  *string                `json:"replyPolicy,omitempty"`   // ✅ FIX: Accept replyPolicy updates
	AccessLevel  *string                `json:"accessLevel,omitempty"`   // ✅ FIX: Accept accessLevel updates
	PriceCents   *int                   `json:"priceCents,omitempty"`    // ✅ FIX: Accept price updates
}

// UpdatePost обновляет существующий пост
// PUT /api/posts/:id
func (h *PostsHandler) UpdatePost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Получаем существующий пост
	var post models.Post
	if err := h.db.DB.
		Where("is_deleted = ? OR is_deleted IS NULL", false).
		First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Проверяем права доступа - только владелец может редактировать
	if post.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You don't have permission to edit this post",
		})
	}

	// Парсим запрос
	var req UpdatePostRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// ✅ FIX: Properly detect if mediaIds field was sent (distinguish nil vs empty array)
	var mediaIDs *[]string
	if req.MediaIDsAlt != nil {
		// Prefer camelCase from new frontend (sent explicitly, even if empty)
		mediaIDs = req.MediaIDsAlt
		fmt.Printf("[UpdatePost] Using mediaIds (camelCase): %v\n", *mediaIDs)
	} else if req.MediaIDs != nil {
		// Fallback to snake_case for backward compatibility (sent explicitly, even if empty)
		mediaIDs = req.MediaIDs
		fmt.Printf("[UpdatePost] Using media_ids (snake_case): %v\n", *mediaIDs)
	} else {
		fmt.Printf("[UpdatePost] No mediaIds field sent - will not modify media\n")
	}

	fmt.Printf("[UpdatePost DEBUG] Request received for post %s:\n", postID)
	fmt.Printf("  Content: %v\n", req.Content)
	fmt.Printf("  Metadata: %+v\n", req.Metadata)
	fmt.Printf("  MediaIDs (merged): %v\n", mediaIDs)
	fmt.Printf("  ReplyPolicy: %v\n", req.ReplyPolicy)

	// Обновляем пост в транзакции
	err = h.db.DB.Transaction(func(tx *gorm.DB) error {
		updates := make(map[string]interface{})
		
		// Track if actual content changed (for edited_at)
		contentChanged := false

		// Обновляем title если передан
		if req.Title != nil {
			// Compare with existing title
			if *req.Title != post.Title {
				contentChanged = true
				updates["title"] = *req.Title
				fmt.Printf("[UpdatePost] 📝 Title changed (old: '%s', new: '%s')\n", post.Title, *req.Title)
			} else {
				fmt.Printf("[UpdatePost] ℹ️  Title unchanged\n")
			}
		}

		// Обновляем контент если передан
		if req.Content != nil {
			sanitizedContent := utils.SanitizeUserInput(*req.Content)
			if len(sanitizedContent) == 0 {
				return fmt.Errorf("content cannot be empty")
			}
			
			// Compare with existing content
			if sanitizedContent != post.Content {
				contentChanged = true
				contentHTML := utils.SanitizeHTML(sanitizedContent)
				updates["content"] = sanitizedContent
				updates["content_html"] = contentHTML
				fmt.Printf("[UpdatePost] 📝 Content changed (old len: %d, new len: %d)\n", len(post.Content), len(sanitizedContent))
			} else {
				fmt.Printf("[UpdatePost] ℹ️  Content unchanged\n")
			}
		}

		// Обновляем metadata если передан
		if req.Metadata != nil {
			// Compare metadata to detect changes
			oldMetadataJSON, _ := json.Marshal(post.Metadata)
			newMetadataJSON, _ := json.Marshal(req.Metadata)
			if string(oldMetadataJSON) != string(newMetadataJSON) {
				contentChanged = true
				fmt.Printf("[UpdatePost] 📝 Metadata changed\n")
			}
			
			updates["metadata"] = req.Metadata
			fmt.Printf("[UpdatePost DEBUG] Updating metadata: %+v\n", req.Metadata)
			
			// Extract category from metadata and update column (same as CreatePost)
			if cat, ok := req.Metadata["category"].(string); ok {
				updates["category"] = cat
				fmt.Printf("[UpdatePost DEBUG] Extracted and updating category column: %s\n", cat)
			}
			
			// Extract access_level from metadata and update column (same as category)
			if accessLevel, ok := req.Metadata["access_level"].(string); ok {
				updates["access_level"] = accessLevel
				fmt.Printf("[UpdatePost DEBUG] Extracted and updating access_level column: %s\n", accessLevel)
			}
		}

		// ✅ FIX: Обновляем reply_policy если передан
		if req.ReplyPolicy != nil {
			// Валидация reply_policy
			validReplyPolicies := map[string]bool{
				"everyone":    true,
				"following":   true,
				"subscribers": true,
				"no-one":      true,
			}
			if !validReplyPolicies[*req.ReplyPolicy] {
				return fmt.Errorf("invalid reply_policy: %s", *req.ReplyPolicy)
			}
			updates["reply_policy"] = *req.ReplyPolicy
			fmt.Printf("[UpdatePost DEBUG] Updating reply_policy: %s\n", *req.ReplyPolicy)
		}

		// ✅ FIX: Обновляем access_level если передан
		if req.AccessLevel != nil {
			// Преобразуем "paid" в "pay-per-post" для совместимости
			accessLevel := *req.AccessLevel
			if accessLevel == "paid" || accessLevel == "pay-per-view" {
				accessLevel = "pay-per-post"
			}

			// Валидация access_level
			validAccessLevels := map[string]bool{
				"free":             true,
				"pay-per-post":     true,
				"subscribers-only": true,
				"followers-only":   true,
				"premium":          true,
			}
			if !validAccessLevels[accessLevel] {
				return fmt.Errorf("invalid access_level: %s", accessLevel)
			}

			// Валидация для pay-per-post - требует цену
			if accessLevel == "pay-per-post" {
				if req.PriceCents == nil || *req.PriceCents <= 0 {
					return fmt.Errorf("pay-per-post requires a price greater than 0")
				}
			}

			updates["access_level"] = accessLevel
			fmt.Printf("[UpdatePost DEBUG] Updating access_level: %s\n", accessLevel)
		}

		// ✅ FIX: Обновляем price_cents если передан
		if req.PriceCents != nil {
			updates["price_cents"] = *req.PriceCents
			fmt.Printf("[UpdatePost DEBUG] Updating price_cents: %d\n", *req.PriceCents)
		}

		// Check media changes (only if mediaIds field was explicitly sent)
		if mediaIDs != nil {
			actualMediaIDs := *mediaIDs // Dereference pointer
			
			// Get current media IDs to compare
			var oldMediaIDs []uuid.UUID
			if err := tx.Model(&models.Media{}).
				Where("post_id = ?", postID).
				Pluck("id", &oldMediaIDs).Error; err != nil {
				return err
			}
			
			// Convert new media IDs for comparison
			newMediaMap := make(map[uuid.UUID]bool)
			for _, mediaIDStr := range actualMediaIDs {
				if mediaID, err := uuid.Parse(mediaIDStr); err == nil {
					newMediaMap[mediaID] = true
				}
			}
			
			// Check if media list changed (different count or different IDs)
			if len(oldMediaIDs) != len(actualMediaIDs) {
				contentChanged = true
				fmt.Printf("[UpdatePost] 📝 Media count changed (old: %d, new: %d)\n", len(oldMediaIDs), len(actualMediaIDs))
			} else {
				// Same count, check if IDs are different
				for _, oldID := range oldMediaIDs {
					if !newMediaMap[oldID] {
						contentChanged = true
						fmt.Printf("[UpdatePost] 📝 Media IDs changed\n")
						break
					}
				}
			}
		}
		
		// ONLY set edited_at if content actually changed
		if contentChanged {
			now := time.Now()
			updates["edited_at"] = &now
			fmt.Printf("[UpdatePost] ✅ Content changed - setting edited_at to %v\n", now)
		} else {
			fmt.Printf("[UpdatePost] ℹ️  No content changes detected - edited_at will not be updated\n")
		}

		// Обновляем updated_at (always)
		updates["updated_at"] = time.Now()

		// Применяем обновления
		if err := tx.Model(&post).Updates(updates).Error; err != nil {
			return err
		}

		// ✅ FIX: Handle media updates even if mediaIDs is empty (user removed all media)
		// Check if mediaIDs field was explicitly sent (not nil)
		if mediaIDs != nil {
			actualMediaIDs := *mediaIDs // Dereference pointer to get actual slice
			
			// 🗑️ STEP 1: Get current media IDs attached to this post
			var oldMediaIDs []uuid.UUID
			if err := tx.Model(&models.Media{}).
				Where("post_id = ?", postID).
				Pluck("id", &oldMediaIDs).Error; err != nil {
				return err
			}

			fmt.Printf("[UpdatePost] 📸 Current media: %v\n", oldMediaIDs)
			fmt.Printf("[UpdatePost] 📸 New media: %v\n", actualMediaIDs)
			
			// ✅ If actualMediaIDs is empty array [], user wants to remove ALL media
			if len(actualMediaIDs) == 0 && len(oldMediaIDs) > 0 {
				fmt.Printf("[UpdatePost] 🗑️ User removing ALL media (empty array sent)\n")
				contentChanged = true
			}

			// STEP 2: Convert new media IDs to UUID for comparison
			newMediaMap := make(map[uuid.UUID]bool)
			for _, mediaIDStr := range actualMediaIDs {
				if mediaID, err := uuid.Parse(mediaIDStr); err == nil {
					newMediaMap[mediaID] = true
				}
			}

			// STEP 3: Identify media to DELETE (in old list but not in new list)
			var mediaToDelete []uuid.UUID
			for _, oldID := range oldMediaIDs {
				if !newMediaMap[oldID] {
					mediaToDelete = append(mediaToDelete, oldID)
				}
			}

			fmt.Printf("[UpdatePost] 🗑️ Media to delete: %v\n", mediaToDelete)

			// STEP 4: Orphan all old media (set post_id = NULL)
			if err := tx.Model(&models.Media{}).
				Where("post_id = ?", postID).
				Update("post_id", nil).Error; err != nil {
				return err
			}

			// STEP 5: Delete orphaned media (files + DB records)
			if len(mediaToDelete) > 0 {
				for _, mediaID := range mediaToDelete {
					var media models.Media
					if err := tx.Where("id = ?", mediaID).First(&media).Error; err != nil {
						fmt.Printf("[UpdatePost] ⚠️ Media %s not found, skipping: %v\n", mediaID, err)
						continue
					}

					// Delete file from S3 or local filesystem
					if h.useS3 && h.s3Storage != nil {
						// Extract S3 key from CloudFront URL
						s3Key := strings.TrimPrefix(media.URL, "https://"+os.Getenv("CLOUDFRONT_DOMAIN")+"/")
						
						ctx := context.Background()
						if err := h.s3Storage.DeleteFile(ctx, s3Key); err != nil {
							fmt.Printf("[UpdatePost] ⚠️ Failed to delete S3 file %s: %v\n", s3Key, err)
						} else {
							fmt.Printf("[UpdatePost] ✅ Deleted S3 file: %s\n", s3Key)
						}

						// Delete thumbnail if exists
						if media.ThumbnailURL != "" {
							thumbKey := strings.TrimPrefix(media.ThumbnailURL, "https://"+os.Getenv("CLOUDFRONT_DOMAIN")+"/")
							h.s3Storage.DeleteFile(ctx, thumbKey)
						}
					} else {
						// Local filesystem deletion
						filename := filepath.Base(media.URL)
						filePath := filepath.Join(h.uploadDir, filename)
						if err := os.Remove(filePath); err != nil {
							fmt.Printf("[UpdatePost] ⚠️ Failed to delete local file %s: %v\n", filePath, err)
						} else {
							fmt.Printf("[UpdatePost] ✅ Deleted local file: %s\n", filePath)
						}

						// Delete thumbnail
						if media.ThumbnailURL != "" {
							thumbFilename := filepath.Base(media.ThumbnailURL)
							thumbPath := filepath.Join(h.uploadDir, thumbFilename)
							os.Remove(thumbPath)
						}
					}

					// Delete DB record
					if err := tx.Delete(&media).Error; err != nil {
						fmt.Printf("[UpdatePost] ⚠️ Failed to delete media record %s: %v\n", mediaID, err)
					} else {
						fmt.Printf("[UpdatePost] ✅ Deleted media record: %s\n", mediaID)
					}
				}
			}

			// STEP 6: Attach new media to post
			for _, mediaIDStr := range actualMediaIDs {
				mediaID, err := uuid.Parse(mediaIDStr)
				if err != nil {
					fmt.Printf("[UpdatePost] ⚠️ Invalid media ID format: %s\n", mediaIDStr)
					continue
				}

				// Проверяем что медиа принадлежит пользователю
				var media models.Media
				if err := tx.Where("id = ? AND user_id = ? AND status = ?", 
					mediaID, userID, "ready").First(&media).Error; err != nil {
					fmt.Printf("[UpdatePost] ⚠️ Media %s not found or not ready: %v\n", mediaIDStr, err)
					continue
				}

				// Привязываем к посту
				if err := tx.Model(&models.Media{}).
					Where("id = ?", mediaID).
					Update("post_id", postID).Error; err != nil {
					fmt.Printf("[UpdatePost] ❌ Failed to attach media %s: %v\n", mediaIDStr, err)
					return err
				}
				
				fmt.Printf("[UpdatePost] ✅ Attached media %s to post %s\n", mediaIDStr, postID)
			}
		}

		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update post: " + err.Error(),
		})
	}

	// Загружаем обновленный пост с полной информацией
	var updatedPost models.Post
	if err := h.db.DB.
		Preload("User").
		Preload("Media").
		First(&updatedPost, postID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch updated post",
		})
	}

	// Добавляем информацию о лайках текущего пользователя
	var like models.Like
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&like).Error
	updatedPost.IsLiked = (err == nil)

	var retweet models.Retweet
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&retweet).Error
	updatedPost.IsRetweeted = (err == nil)

	var bookmark models.Bookmark
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&bookmark).Error
	updatedPost.IsBookmarked = (err == nil)

	fmt.Printf("[UpdatePost] ✅ Post %s updated successfully\n", postID)

	// Конвертируем в DTO
	dto := toPostDTO(updatedPost, userID)
	return c.Status(fiber.StatusOK).JSON(dto)
}

// DeletePost удаляет пост (soft delete)
func (h *PostsHandler) DeletePost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Проверяем, что пост существует и не удален
	var post models.Post
	if err := h.db.DB.
		Where("is_deleted = ?", false).
		First(&post, postID).Error; err != nil {

		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Получаем информацию о пользователе для проверки роли
	var user models.User
	if err := h.db.DB.First(&user, userID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user",
		})
	}

	// Разрешаем удаление если пользователь является админом ИЛИ владельцем поста
	if user.Role != "admin" && post.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You don't have permission to delete this post",
		})
	}

	// Soft delete: устанавливаем is_deleted = true и deleted_at = NOW()
	now := time.Now()
	updates := map[string]interface{}{
		"is_deleted": true,
		"deleted_at": now,
	}

	if err := h.db.DB.Model(&post).Updates(updates).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete post",
		})
	}

	// ⚠️ ВАЖНО: запрашиваем пост ещё раз, уже в удалённом состоянии
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		// теоретически не должно случиться, но обработаем
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch deleted post",
		})
	}

	// Возвращаем сам пост в JSON
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"post":    post,
	})
}

// LikePost добавляет лайк посту
func (h *PostsHandler) LikePost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Проверяем существование поста
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Проверяем, не лайкнул ли уже
	var existingLike models.Like
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&existingLike).Error
	if err == nil {
		// Лайк уже существует, возвращаем успех (идемпотентность)
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"message": "Post already liked",
			"success": true,
		})
	}

	// Создаем лайк
	like := models.Like{
		ID:        uuid.New(),
		UserID:    userID,
		PostID:    postID,
		CreatedAt: time.Now(),
	}

	if err := h.db.DB.Create(&like).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to like post",
		})
	}

	// Обновляем счетчик лайков
	h.db.DB.Model(&post).Update("likes_count", gorm.Expr("likes_count + 1"))

	// Создаем уведомление для автора поста (если это не сам автор) с WebSocket push
	if post.UserID != userID {
		// Определяем тип уведомления: comment_like для комментариев, like для постов
		notificationType := "like"
		if post.ReplyToID != nil {
			// Это комментарий (reply/comment)
			notificationType = "comment_like"
			fmt.Printf("[LikePost] 💬 Comment like detected: comment_id=%s, author=%s, liker=%s\n", 
				postID, post.UserID, userID)
		} else {
			// Это обычный пост
			fmt.Printf("[LikePost] 📝 Post like detected: post_id=%s, author=%s, liker=%s\n", 
				postID, post.UserID, userID)
		}

		// Создаем notification в DB и отправляем через WebSocket
		_, err := h.notificationService.CreateNotification(services.CreateNotificationParams{
			UserID:     post.UserID,     // Автор получает уведомление
			FromUserID: &userID,          // Кто лайкнул
			Type:       notificationType, // "like" или "comment_like"
			PostID:     &postID,          // ID поста/комментария
		})
		
		if err != nil {
			// Логируем ошибку, но не прерываем операцию лайка
			fmt.Printf("[LikePost] ⚠️  Failed to send notification: %v\n", err)
		} else {
			fmt.Printf("[LikePost] ✅ Notification sent (type=%s) via WebSocket to user %s\n", 
				notificationType, post.UserID)
		}
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message": "Post liked successfully",
	})
}

// UnlikePost убирает лайк с поста
func (h *PostsHandler) UnlikePost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	fmt.Printf("\n========== [UnlikePost] START ==========\n")
	fmt.Printf("UserID: %s\n", userID)
	fmt.Printf("PostID: %s\n", postID)

	// Get post to know the author (for notification deletion)
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		fmt.Printf("[UnlikePost] Warning: Failed to fetch post for notification cleanup: %v\n", err)
	}

	// Use transaction to ensure atomicity and handle duplicates
	err = h.db.DB.Transaction(func(tx *gorm.DB) error {
		// Find all likes (in case of duplicates - database constraint should prevent this)
		var likes []models.Like
		if err := tx.Where("user_id = ? AND post_id = ?", userID, postID).Find(&likes).Error; err != nil {
			fmt.Printf("❌ Error querying likes: %v\n", err)
			return err
		}

		if len(likes) == 0 {
			fmt.Printf("⚠️  No likes found - returning success (idempotent)\n")
			fmt.Printf("============================================\n\n")
			// Return success anyway (idempotent - unliking already-unliked post is OK)
			return nil
		}

		fmt.Printf("✅ Found %d like record(s) to delete\n", len(likes))

		if len(likes) > 1 {
			fmt.Printf("🚨 WARNING: Found %d duplicate like records! This should not happen with unique constraint.\n", len(likes))
		}

		// Delete all like records (handles duplicate case if constraint is missing)
		result := tx.Where("user_id = ? AND post_id = ?", userID, postID).Delete(&models.Like{})
		if result.Error != nil {
			fmt.Printf("❌ Failed to delete likes: %v\n", result.Error)
			return result.Error
		}

		fmt.Printf("✅ Deleted %d like record(s)\n", result.RowsAffected)

		// Decrement count by actual number deleted (use GREATEST to prevent negative)
		if result.RowsAffected > 0 {
			if err := tx.Model(&models.Post{}).
				Where("id = ?", postID).
				Update("likes_count", gorm.Expr("GREATEST(likes_count - ?, 0)", result.RowsAffected)).Error; err != nil {
				fmt.Printf("❌ Failed to update likes_count: %v\n", err)
				return err
			}
			fmt.Printf("✅ Decremented likes_count by %d\n", result.RowsAffected)
		}

		return nil
	})

	if err != nil {
		fmt.Printf("❌ Transaction failed: %v\n", err)
		fmt.Printf("============================================\n\n")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to unlike post",
		})
	}

	// VERIFY: Query to confirm deletion (diagnostic)
	var verifyLike models.Like
	verifyErr := h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&verifyLike).Error
	if verifyErr == gorm.ErrRecordNotFound {
		fmt.Printf("✅ VERIFIED: Like record deleted successfully\n")
	} else if verifyErr == nil {
		fmt.Printf("🚨 CRITICAL: Like record STILL EXISTS after delete! ID=%s\n", verifyLike.ID)
		fmt.Printf("   This indicates a database transaction or constraint issue.\n")
	} else {
		fmt.Printf("⚠️  Verification query error: %v\n", verifyErr)
	}

	// Удаляем уведомление о лайке (если оно существует)
	if post.ID != uuid.Nil {
		if err := h.notificationService.DeleteNotification(userID, post.UserID, "like", &postID); err != nil {
			fmt.Printf("[UnlikePost] Warning: Failed to delete like notification: %v\n", err)
		}
	}

	fmt.Printf("============================================\n\n")

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Post unliked successfully",
	})
}

// RetweetPost создает ретвит поста
func (h *PostsHandler) RetweetPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Проверяем существование поста
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Проверяем, не ретвитнул ли уже
	var existingRetweet models.Retweet
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&existingRetweet).Error
	if err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Post already retweeted",
		})
	}

	// Создаем ретвит
	retweet := models.Retweet{
		ID:        uuid.New(),
		UserID:    userID,
		PostID:    postID,
		CreatedAt: time.Now(),
	}

	if err := h.db.DB.Create(&retweet).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to retweet post",
		})
	}

	// Обновляем счетчик ретвитов
	h.db.DB.Model(&post).Update("retweets_count", gorm.Expr("retweets_count + 1"))

	// Создаем уведомление для автора поста (если это не сам автор) с WebSocket push
	if post.UserID != userID {
		_, err := h.notificationService.CreateNotification(services.CreateNotificationParams{
			UserID:     post.UserID,
			FromUserID: &userID,
			Type:       "retweet",
			PostID:     &postID,
		})
		if err != nil {
			fmt.Printf("[RetweetPost] Warning: Failed to create retweet notification: %v\n", err)
		}
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message": "Post retweeted successfully",
	})
}

// UnretweetPost убирает ретвит поста
func (h *PostsHandler) UnretweetPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	fmt.Printf("\n========== [UnretweetPost] START ==========\n")
	fmt.Printf("UserID: %s\n", userID)
	fmt.Printf("PostID: %s\n", postID)

	// Get post to know the author (for notification deletion)
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		fmt.Printf("[UnretweetPost] Warning: Failed to fetch post for notification cleanup: %v\n", err)
	}

	// Use transaction to ensure atomicity and handle duplicates
	err = h.db.DB.Transaction(func(tx *gorm.DB) error {
		// Find all retweets (in case of duplicates - database constraint should prevent this)
		var retweets []models.Retweet
		if err := tx.Where("user_id = ? AND post_id = ?", userID, postID).Find(&retweets).Error; err != nil {
			fmt.Printf("❌ Error querying retweets: %v\n", err)
			return err
		}

		if len(retweets) == 0 {
			fmt.Printf("⚠️  No retweets found - returning success (idempotent)\n")
			fmt.Printf("============================================\n\n")
			// Return success anyway (idempotent - unretweeting already-unretweeted post is OK)
			return nil
		}

		fmt.Printf("✅ Found %d retweet record(s) to delete\n", len(retweets))

		if len(retweets) > 1 {
			fmt.Printf("🚨 WARNING: Found %d duplicate retweet records! This should not happen with unique constraint.\n", len(retweets))
		}

		// Delete all retweet records (handles duplicate case if constraint is missing)
		result := tx.Where("user_id = ? AND post_id = ?", userID, postID).Delete(&models.Retweet{})
		if result.Error != nil {
			fmt.Printf("❌ Failed to delete retweets: %v\n", result.Error)
			return result.Error
		}

		fmt.Printf("✅ Deleted %d retweet record(s)\n", result.RowsAffected)

		// Decrement count by actual number deleted (use GREATEST to prevent negative)
		if result.RowsAffected > 0 {
			if err := tx.Model(&models.Post{}).
				Where("id = ?", postID).
				Update("retweets_count", gorm.Expr("GREATEST(retweets_count - ?, 0)", result.RowsAffected)).Error; err != nil {
				fmt.Printf("❌ Failed to update retweets_count: %v\n", err)
				return err
			}
			fmt.Printf("✅ Decremented retweets_count by %d\n", result.RowsAffected)
		}

		return nil
	})

	if err != nil {
		fmt.Printf("❌ Transaction failed: %v\n", err)
		fmt.Printf("============================================\n\n")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to unretweet post",
		})
	}

	// VERIFY: Query to confirm deletion (diagnostic)
	var verifyRetweet models.Retweet
	verifyErr := h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&verifyRetweet).Error
	if verifyErr == gorm.ErrRecordNotFound {
		fmt.Printf("✅ VERIFIED: Retweet record deleted successfully\n")
	} else if verifyErr == nil {
		fmt.Printf("🚨 CRITICAL: Retweet record STILL EXISTS after delete! ID=%s\n", verifyRetweet.ID)
		fmt.Printf("   This indicates a database transaction or constraint issue.\n")
	} else {
		fmt.Printf("⚠️  Verification query error: %v\n", verifyErr)
	}

	// Удаляем уведомление о ретвите (если оно существует)
	if post.ID != uuid.Nil {
		if err := h.notificationService.DeleteNotification(userID, post.UserID, "retweet", &postID); err != nil {
			fmt.Printf("[UnretweetPost] Warning: Failed to delete retweet notification: %v\n", err)
		}
	}

	fmt.Printf("============================================\n\n")

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Post unretweeted successfully",
	})
}

// BookmarkPost добавляет пост в закладки
func (h *PostsHandler) BookmarkPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Проверяем существование поста
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Проверяем, не добавлен ли уже в закладки
	var existingBookmark models.Bookmark
	err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&existingBookmark).Error
	if err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Post already bookmarked",
		})
	}

	// Создаем закладку
	bookmark := models.Bookmark{
		ID:        uuid.New(),
		UserID:    userID,
		PostID:    postID,
		CreatedAt: time.Now(),
	}

	if err := h.db.DB.Create(&bookmark).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to bookmark post",
		})
	}

	// Increment bookmark_count
	h.db.DB.Model(&models.Post{}).Where("id = ?", postID).Update("bookmark_count", gorm.Expr("bookmark_count + 1"))

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message": "Post bookmarked successfully",
	})
}

// UnbookmarkPost убирает пост из закладок
func (h *PostsHandler) UnbookmarkPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	fmt.Printf("\n========== [UnbookmarkPost] START ==========\n")
	fmt.Printf("UserID: %s\n", userID)
	fmt.Printf("PostID: %s\n", postID)

	// Use transaction to ensure atomicity and handle duplicates
	err = h.db.DB.Transaction(func(tx *gorm.DB) error {
		// Find all bookmarks (in case of duplicates - database constraint should prevent this)
		var bookmarks []models.Bookmark
		if err := tx.Where("user_id = ? AND post_id = ?", userID, postID).Find(&bookmarks).Error; err != nil {
			fmt.Printf("❌ Error querying bookmarks: %v\n", err)
			return err
		}

		if len(bookmarks) == 0 {
			fmt.Printf("⚠️  No bookmarks found - returning success (idempotent)\n")
			fmt.Printf("============================================\n\n")
			// Return success anyway (idempotent - unbookmarking already-unbookmarked post is OK)
			return nil
		}

		fmt.Printf("✅ Found %d bookmark record(s) to delete\n", len(bookmarks))

		if len(bookmarks) > 1 {
			fmt.Printf("🚨 WARNING: Found %d duplicate bookmark records! This should not happen with unique constraint.\n", len(bookmarks))
		}

		// Delete all bookmark records (handles duplicate case if constraint is missing)
		result := tx.Where("user_id = ? AND post_id = ?", userID, postID).Delete(&models.Bookmark{})
		if result.Error != nil {
			fmt.Printf("❌ Failed to delete bookmarks: %v\n", result.Error)
			return result.Error
		}

		fmt.Printf("✅ Deleted %d bookmark record(s)\n", result.RowsAffected)

		// Decrement count by actual number deleted (use GREATEST to prevent negative)
		if result.RowsAffected > 0 {
			if err := tx.Model(&models.Post{}).
				Where("id = ?", postID).
				Update("bookmark_count", gorm.Expr("GREATEST(bookmark_count - ?, 0)", result.RowsAffected)).Error; err != nil {
				fmt.Printf("❌ Failed to update bookmark_count: %v\n", err)
				return err
			}
			fmt.Printf("✅ Decremented bookmark_count by %d\n", result.RowsAffected)
		}

		return nil
	})

	if err != nil {
		fmt.Printf("❌ Transaction failed: %v\n", err)
		fmt.Printf("============================================\n\n")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to unbookmark post",
		})
	}

	// VERIFY: Query to confirm deletion (diagnostic)
	var verifyBookmark models.Bookmark
	verifyErr := h.db.DB.Where("user_id = ? AND post_id = ?", userID, postID).First(&verifyBookmark).Error
	if verifyErr == gorm.ErrRecordNotFound {
		fmt.Printf("✅ VERIFIED: Bookmark record deleted successfully\n")
	} else if verifyErr == nil {
		fmt.Printf("🚨 CRITICAL: Bookmark record STILL EXISTS after delete! ID=%s\n", verifyBookmark.ID)
		fmt.Printf("   This indicates a database transaction or constraint issue.\n")
	} else {
		fmt.Printf("⚠️  Verification query error: %v\n", verifyErr)
	}

	fmt.Printf("============================================\n\n")

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Post unbookmarked successfully",
	})
}

// GetUserBookmarks возвращает закладки пользователя
func (h *PostsHandler) GetUserBookmarks(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)

	var bookmarks []models.Bookmark
	if err := h.db.DB.
		Joins("JOIN posts ON posts.id = bookmarks.post_id").
		Where("bookmarks.user_id = ? AND (posts.is_deleted = ? OR posts.is_deleted IS NULL)", userID, false).
		Preload("Post.User").
		Preload("Post.Media").
		Order("bookmarks.created_at DESC").
		Find(&bookmarks).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch bookmarks",
		})
	}

	// Извлекаем посты из закладок
	posts := make([]models.Post, 0, len(bookmarks))
	for _, bookmark := range bookmarks {
		// Double check: only include non-deleted posts
		if !bookmark.Post.IsDeleted {
			posts = append(posts, bookmark.Post)
		}
	}

	// ✅ FIX: Add engagement data for each post
	for i := range posts {
		// Since these posts are FROM bookmarks table, they're ALL bookmarked
		posts[i].IsBookmarked = true
		
		// Check if user liked this post
		var like models.Like
		err := h.db.DB.Where("user_id = ? AND post_id = ?", userID, posts[i].ID).First(&like).Error
		posts[i].IsLiked = (err == nil)
		
		// Check if user retweeted this post
		var retweet models.Retweet
		err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, posts[i].ID).First(&retweet).Error
		posts[i].IsRetweeted = (err == nil)
	}

	fmt.Printf("[GetUserBookmarks] ✅ Returning %d bookmarked posts with engagement data\n", len(posts))

	// Convert to DTOs for clean JSON serialization
	dtos := toPostDTOList(posts, userID)

	return c.JSON(dtos)
}

// PinPost pins a post to user's profile (only owner can pin, 1 pinned post per user)
// POST /api/posts/:id/pin
func (h *PostsHandler) PinPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Check if post exists and belongs to user
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Only owner can pin their own post
	if post.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You can only pin your own posts",
		})
	}

	// Already pinned?
	if post.IsPinned {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"message": "Post already pinned",
			"success": true,
		})
	}

	// TRANSACTION: Unpin old + Pin new (only 1 pinned post per user)
	err = h.db.DB.Transaction(func(tx *gorm.DB) error {
		// Step 1: Unpin all other posts by this user
		if err := tx.Model(&models.Post{}).
			Where("user_id = ? AND is_pinned = ?", userID, true).
			Update("is_pinned", false).Error; err != nil {
			return err
		}

		// Step 2: Pin this post
		if err := tx.Model(&post).Update("is_pinned", true).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to pin post",
		})
	}

	fmt.Printf("[PinPost] ✅ Post %s pinned by user %s\n", postID, userID)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Post pinned successfully",
		"success": true,
	})
}

// UnpinPost unpins a post from user's profile
// DELETE /api/posts/:id/pin
func (h *PostsHandler) UnpinPost(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Check if post exists and belongs to user
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Only owner can unpin their own post
	if post.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You can only unpin your own posts",
		})
	}

	// Unpin the post
	if err := h.db.DB.Model(&post).Update("is_pinned", false).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to unpin post",
		})
	}

	fmt.Printf("[UnpinPost] ✅ Post %s unpinned by user %s\n", postID, userID)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Post unpinned successfully",
		"success": true,
	})
}

// GetPostReplies возвращает комментарии (replies) к посту, включая вложенные ответы
func (h *PostsHandler) GetPostReplies(c *fiber.Ctx) error {
	postID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Проверяем существование поста
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// ⭐ BLOCK FILTERING: Get blocked user IDs (bidirectional) if user is authenticated
	var blockedIDs []uuid.UUID
	if userID, ok := c.Locals("userID").(uuid.UUID); ok {
		h.db.DB.Raw(`
			SELECT blocked_id FROM user_blocks WHERE blocker_id = ?
			UNION
			SELECT blocker_id FROM user_blocks WHERE blocked_id = ?
		`, userID, userID).Scan(&blockedIDs)
	}

	// Получаем ВСЕ посты которые являются частью этой ветки
	// (прямые ответы на пост + ответы на комментарии)
	var allReplies []models.Post

	// Сначала получаем ID всех прямых ответов на пост (только не удаленные, не от blocked users, не новостные комментарии)
	var directReplyIDs []uuid.UUID
	directQuery := h.db.DB.Model(&models.Post{}).
		Where("reply_to_id = ? AND (is_deleted = ? OR is_deleted IS NULL) AND (news_id IS NULL)", postID, false)
	
	// ⭐ Exclude blocked users from direct replies
	if len(blockedIDs) > 0 {
		directQuery = directQuery.Where("user_id NOT IN ?", blockedIDs)
	}
	
	directQuery.Pluck("id", &directReplyIDs)

	// Затем получаем ID всех вложенных ответов (ответы на ответы)
	var allReplyIDs []uuid.UUID
	allReplyIDs = append(allReplyIDs, directReplyIDs...)

	// Рекурсивно находим все вложенные ответы (только не удаленные, не от blocked users, не новостные комментарии)
	for len(directReplyIDs) > 0 {
		var nestedIDs []uuid.UUID
		nestedQuery := h.db.DB.Model(&models.Post{}).
			Where("reply_to_id IN ? AND (is_deleted = ? OR is_deleted IS NULL) AND (news_id IS NULL)", directReplyIDs, false)
		
		// ⭐ Exclude blocked users from nested replies too
		if len(blockedIDs) > 0 {
			nestedQuery = nestedQuery.Where("user_id NOT IN ?", blockedIDs)
		}
		
		nestedQuery.Pluck("id", &nestedIDs)

		if len(nestedIDs) == 0 {
			break
		}

		allReplyIDs = append(allReplyIDs, nestedIDs...)
		directReplyIDs = nestedIDs
	}

	// Теперь получаем все эти посты с полной информацией (только не удаленные)
	if len(allReplyIDs) > 0 {
		if err := h.db.DB.
			Preload("User").
			Preload("Media").
			Where("id IN ? AND (is_deleted = ? OR is_deleted IS NULL)", allReplyIDs, false).
			Order("created_at DESC").
			Find(&allReplies).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to fetch replies",
			})
		}
	}

	// Добавляем информацию о том, лайкнул ли текущий пользователь каждый ответ
	currentUserID := uuid.Nil
	userID, ok := c.Locals("userID").(uuid.UUID)
	if ok {
		currentUserID = userID
		for i := range allReplies {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&like).Error
			allReplies[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&retweet).Error
			allReplies[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&bookmark).Error
			allReplies[i].IsBookmarked = (err == nil)
		}
	}

	// Конвертируем в DTO
	dtos := toPostDTOList(allReplies, currentUserID)
	return c.JSON(dtos)
}

// checkReplyPermission проверяет, может ли пользователь ответить на пост согласно reply_policy
func (h *PostsHandler) checkReplyPermission(tx *gorm.DB, userID uuid.UUID, parentPost models.Post) error {
	// Автор поста всегда может отвечать на свой пост
	if parentPost.UserID == userID {
		return nil
	}

	switch parentPost.ReplyPolicy {
	case "everyone":
		// Все могут отвечать
		return nil

	case "following":
		// Только фолловеры автора (те, кто подписан на автора) могут отвечать
		var follow models.Follow
		err := tx.Where("follower_id = ? AND following_id = ?", userID, parentPost.UserID).First(&follow).Error
		if err != nil {
			if err == gorm.ErrRecordNotFound {
				return fmt.Errorf("Chỉ những người theo dõi tác giả mới được bình luận")
			}
			return fmt.Errorf("ошибка проверки подписки: %w", err)
		}
		return nil

	case "subscribers":
		// Только платные подписчики автора поста могут отвечать
		var subscription models.Subscription
		err := tx.Where("user_id = ? AND creator_id = ? AND status = ?", 
			userID, parentPost.UserID, "active").First(&subscription).Error
		if err != nil {
			if err == gorm.ErrRecordNotFound {
				return fmt.Errorf("Chỉ người đăng ký trả phí mới được bình luận")
			}
			return fmt.Errorf("ошибка проверки подписки: %w", err)
		}
		return nil

	case "no-one":
		// Никто не может отвечать (кроме автора, но это проверено выше)
		return fmt.Errorf("Không ai được phép bình luận vào bài viết này")

	default:
		// Неизвестная политика - по умолчанию запрещаем
		return fmt.Errorf("неизвестная политика ответов: %s", parentPost.ReplyPolicy)
	}
}

// GetNewsReplies возвращает комментарии к новости, включая вложенные ответы
// GET /api/news/:id/replies
func (h *PostsHandler) GetNewsReplies(c *fiber.Ctx) error {
	newsID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid news ID",
		})
	}

	// Проверяем существование новости
	var news models.News
	if err := h.db.DB.First(&news, newsID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "News article not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch news article",
		})
	}

	// ⭐ BLOCK FILTERING: Get blocked user IDs (bidirectional) if user is authenticated
	var blockedIDs []uuid.UUID
	if userID, ok := c.Locals("userID").(uuid.UUID); ok {
		h.db.DB.Raw(`
			SELECT blocked_id FROM user_blocks WHERE blocker_id = ?
			UNION
			SELECT blocker_id FROM user_blocks WHERE blocked_id = ?
		`, userID, userID).Scan(&blockedIDs)
	}

	// Получаем ВСЕ посты которые являются комментариями к этой новости
	// (прямые комментарии + ответы на комментарии)
	var allReplies []models.Post

	// Сначала получаем ID всех прямых комментариев к новости (только не удаленные, не от blocked users)
	var directCommentIDs []uuid.UUID
	directQuery := h.db.DB.Model(&models.Post{}).
		Where("news_id = ? AND reply_to_id IS NULL AND (is_deleted = ? OR is_deleted IS NULL)", newsID, false)
	
	// ⭐ Exclude blocked users from direct comments
	if len(blockedIDs) > 0 {
		directQuery = directQuery.Where("user_id NOT IN ?", blockedIDs)
	}
	
	directQuery.Pluck("id", &directCommentIDs)

	// Затем получаем ID всех вложенных ответов (ответы на комментарии)
	var allCommentIDs []uuid.UUID
	allCommentIDs = append(allCommentIDs, directCommentIDs...)

	// Рекурсивно находим все вложенные ответы (только не удаленные, не от blocked users)
	for len(directCommentIDs) > 0 {
		var nestedIDs []uuid.UUID
		nestedQuery := h.db.DB.Model(&models.Post{}).
			Where("reply_to_id IN ? AND (is_deleted = ? OR is_deleted IS NULL)", directCommentIDs, false)
		
		// ⭐ Exclude blocked users from nested replies
		if len(blockedIDs) > 0 {
			nestedQuery = nestedQuery.Where("user_id NOT IN ?", blockedIDs)
		}
		
		nestedQuery.Pluck("id", &nestedIDs)

		if len(nestedIDs) == 0 {
			break
		}

		allCommentIDs = append(allCommentIDs, nestedIDs...)
		directCommentIDs = nestedIDs
	}

	// Теперь получаем все эти посты с полной информацией (только не удаленные)
	if len(allCommentIDs) > 0 {
		if err := h.db.DB.
			Preload("User").
			Preload("Media").
			Where("id IN ? AND (is_deleted = ? OR is_deleted IS NULL)", allCommentIDs, false).
			Order("created_at DESC").
			Find(&allReplies).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to fetch comments",
			})
		}
	}

	// Добавляем информацию о том, лайкнул ли текущий пользователь каждый комментарий
	currentUserID := uuid.Nil
	userID, ok := c.Locals("userID").(uuid.UUID)
	if ok {
		currentUserID = userID
		for i := range allReplies {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&like).Error
			allReplies[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&retweet).Error
			allReplies[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", userID, allReplies[i].ID).First(&bookmark).Error
			allReplies[i].IsBookmarked = (err == nil)
		}
	}

	fmt.Printf("[GetNewsReplies] ✅ Returning %d comments for news %s\n", len(allReplies), newsID)

	// Конвертируем в DTO
	dtos := toPostDTOList(allReplies, currentUserID)
	return c.JSON(dtos)
}

// applyCropToMedia применяет crop к изображению на сервере
func (h *PostsHandler) applyCropToMedia(tx *gorm.DB, media *models.Media, cropRect CropRectReq) error {
	// Получаем путь к оригинальному файлу
	uploadDir := "./storage/media"
	filename := filepath.Base(media.URL)
	originalPath := filepath.Join(uploadDir, filename)

	// Открываем оригинальное изображение
	file, err := os.Open(originalPath)
	if err != nil {
		return fmt.Errorf("failed to open original image: %w", err)
	}
	defer file.Close()

	// Декодируем изображение
	img, format, err := image.Decode(file)
	if err != nil {
		return fmt.Errorf("failed to decode image: %w", err)
	}

	// Получаем размеры оригинального изображения
	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()

	// Валидируем и обрезаем координаты crop по границам изображения
	x := cropRect.X
	y := cropRect.Y
	w := cropRect.W
	cropH := cropRect.H

	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x+w > srcW {
		w = srcW - x
	}
	if y+cropH > srcH {
		cropH = srcH - y
	}

	if w <= 0 || cropH <= 0 {
		return fmt.Errorf("invalid crop dimensions")
	}

	// Создаем новое изображение с размерами crop
	croppedImg := image.NewRGBA(image.Rect(0, 0, w, cropH))

	// Копируем crop область в новое изображение
	draw.Draw(croppedImg, croppedImg.Bounds(), img, image.Point{X: x, Y: y}, draw.Src)

	// Генерируем имя для cropped файла
	ext := filepath.Ext(filename)
	nameWithoutExt := strings.TrimSuffix(filename, ext)
	croppedFilename := nameWithoutExt + ".crop" + ext
	croppedPath := filepath.Join(uploadDir, croppedFilename)

	// Создаем cropped файл
	outFile, err := os.Create(croppedPath)
	if err != nil {
		return fmt.Errorf("failed to create cropped file: %w", err)
	}
	defer outFile.Close()

	// Кодируем cropped изображение в зависимости от формата
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		err = jpeg.Encode(outFile, croppedImg, &jpeg.Options{Quality: 90})
	case "png":
		err = png.Encode(outFile, croppedImg)
	default:
		return fmt.Errorf("unsupported image format: %s", format)
	}

	if err != nil {
		os.Remove(croppedPath)
		return fmt.Errorf("failed to encode cropped image: %w", err)
	}

	// Получаем размер cropped файла
	fileInfo, err := os.Stat(croppedPath)
	if err != nil {
		return fmt.Errorf("failed to stat cropped file: %w", err)
	}

	// Обновляем запись в БД
	croppedURL := fmt.Sprintf("/storage/media/%s", croppedFilename)
	updates := map[string]interface{}{
		"url":          croppedURL,
		"original_url": media.URL,
		"width":        w,
		"height":       cropH,
		"size_bytes":   fileInfo.Size(),
	}

	if err := tx.Model(media).Updates(updates).Error; err != nil {
		os.Remove(croppedPath)
		return fmt.Errorf("failed to update media record: %w", err)
	}

	return nil
}
