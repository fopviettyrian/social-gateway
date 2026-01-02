package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"custom-backend/internal/cache"
	"custom-backend/internal/models"
	"custom-backend/pkg/email"
	"custom-backend/pkg/storage"
	"gorm.io/gorm"
)

// AccountService handles account lifecycle operations
type AccountService struct {
	db    *gorm.DB
	cache *cache.Cache
}

// NewAccountService creates a new account service
func NewAccountService(db *gorm.DB, cache *cache.Cache) *AccountService {
	return &AccountService{
		db:    db,
		cache: cache,
	}
}

// DeactivateResponse contains deactivation result with device notice token
type DeactivateResponse struct {
	DeletionDate       time.Time `json:"deletion_date"`
	DaysUntilDeletion  int       `json:"days_until_deletion"`
	DeviceNoticeToken  string    `json:"device_notice_token"` // For frontend localStorage
}

// DeactivateAccount marks an account for deactivation with 30-day recovery period
//
// NEW BEHAVIOR (AUTO-RESTORE ON LOGIN):
// - Account is marked as deactivated with current timestamp
// - Deletion is scheduled for 30 days from now
// - Generates device_notice_token for login banner
// - Sends email warning (works with Mailpit in dev)
// - User can SIMPLY LOGIN to auto-restore (no email token needed)
//
// Parameters:
//   - userID: UUID of the user to deactivate
//   - reason: Optional reason for deactivation (for analytics)
//   - emailClient: Email service for sending warning email
//
// Returns:
//   - DeactivateResponse: Contains deletion date and device_notice_token
//   - error: Any error that occurred
func (as *AccountService) DeactivateAccount(userID uuid.UUID, reason string, emailClient email.EmailClient) (*DeactivateResponse, error) {
	// Check if user exists
	var user models.User
	if err := as.db.First(&user, "id = ?", userID).Error; err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}

	// Check if already deactivated
	if user.DeactivatedAt != nil {
		// Return existing deletion date + regenerate token
		existingResponse := &DeactivateResponse{
			DeletionDate:      *user.DeletionScheduledAt,
			DaysUntilDeletion: int(time.Until(*user.DeletionScheduledAt).Hours() / 24),
		}
		return existingResponse, fmt.Errorf("account is already deactivated")
	}

	// Calculate deletion date (30 days from now)
	now := time.Now()
	deletionDate := now.Add(30 * 24 * time.Hour) // 30 days

	// Generate device notice token (32 bytes = 256 bits)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("failed to generate device notice token: %w", err)
	}
	deviceNoticeToken := base64.URLEncoding.EncodeToString(tokenBytes)

	// Hash the token with SHA-256 before storing
	hash := sha256.Sum256([]byte(deviceNoticeToken))
	tokenHash := base64.StdEncoding.EncodeToString(hash[:])

	// Update user record with deactivation + device notice token
	if err := as.db.Model(&user).Updates(map[string]interface{}{
		"deactivated_at":            now,
		"deletion_scheduled_at":     deletionDate,
		"device_notice_token_hash":  tokenHash,
		"device_notice_expires_at":  deletionDate, // Expires when account would be deleted
		"device_notice_created_at":  now,
	}).Error; err != nil {
		return nil, fmt.Errorf("failed to deactivate account: %w", err)
	}

	// Send warning email
	if emailClient != nil {
		emailBody := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: Arial, sans-serif; line-height: 1.6; color: #333; }
        .container { max-width: 600px; margin: 0 auto; padding: 20px; }
        .warning-box { background: #fff3cd; border-left: 4px solid #ffc107; padding: 15px; margin: 20px 0; }
        .danger-box { background: #f8d7da; border-left: 4px solid #dc3545; padding: 15px; margin: 20px 0; }
        .success-box { background: #d4edda; border-left: 4px solid #28a745; padding: 15px; margin: 20px 0; }
        .footer { margin-top: 30px; font-size: 12px; color: #666; }
        a.button { display: inline-block; padding: 12px 24px; background: #007bff; color: white; text-decoration: none; border-radius: 4px; margin: 10px 0; }
    </style>
</head>
<body>
    <div class="container">
        <h2>⚠️ Tài khoản X-18 Social của bạn đã được vô hiệu hóa</h2>
        
        <div class="warning-box">
            <p><strong>Tài khoản của bạn đã được vô hiệu hóa vào:</strong> %s</p>
        </div>
        
        <div class="danger-box">
            <h3>🔴 TÀI KHOẢN SẼ BỊ XÓA HOÀN TOÀN VÀO:</h3>
            <h2 style="margin: 10px 0; color: #dc3545;">%s</h2>
            <p>Còn <strong>30 ngày</strong> để khôi phục tài khoản.</p>
        </div>
        
        <div class="success-box">
            <h3>✅ ĐỂ KHÔI PHỤC TÀI KHOẢN:</h3>
            <p><strong>Chỉ cần đăng nhập lại!</strong></p>
            <p>Không cần làm gì phức tạp - bạn chỉ cần:</p>
            <ol>
                <li>Vào trang đăng nhập: <a href="http://localhost:5173/login">http://localhost:5173/login</a></li>
                <li>Nhập email và mật khẩu như bình thường</li>
                <li>Tài khoản sẽ được khôi phục ngay lập tức!</li>
            </ol>
            <a href="http://localhost:5173/login" class="button">Đăng nhập để khôi phục ngay</a>
        </div>
        
        <h3>📋 Điều gì sẽ xảy ra nếu bạn không khôi phục?</h3>
        <p>Sau 30 ngày (vào %s), tất cả dữ liệu của bạn sẽ bị xóa vĩnh viễn:</p>
        <ul>
            <li>❌ Tất cả bài viết và bình luận</li>
            <li>❌ Danh sách theo dõi và người theo dõi</li>
            <li>❌ Ảnh và video đã tải lên</li>
            <li>❌ Lịch sử giao dịch marketplace</li>
            <li>❌ Thông tin thanh toán</li>
        </ul>
        
        <div class="footer">
            <p><strong>Lý do vô hiệu hóa:</strong> %s</p>
            <p>Email này được gửi tự động. Nếu bạn không yêu cầu vô hiệu hóa tài khoản, vui lòng đăng nhập ngay để khôi phục và bảo vệ tài khoản của bạn.</p>
            <p>© 2025 X-18 Social. All rights reserved.</p>
        </div>
    </div>
</body>
</html>
`, 
			now.Format("02/01/2006 15:04:05"),
			deletionDate.Format("02/01/2006 15:04:05"),
			deletionDate.Format("02/01/2006 15:04:05"),
			func() string { if reason != "" { return reason } else { return "Người dùng tự yêu cầu" } }(),
		)

		emailSubject := "⚠️ [QUAN TRỌNG] Tài khoản X-18 sẽ bị xóa sau 30 ngày"
		
		if err := emailClient.SendEmail(user.Email, emailSubject, emailBody, ""); err != nil {
			log.Printf("[ERROR] Failed to send deactivation warning email to %s: %v", user.Email, err)
			// Don't fail deactivation if email fails - user can still login to restore
		} else {
			log.Printf("[SUCCESS] Deactivation warning email sent to: %s", user.Email)
		}
	}

	// Log the deactivation
	log.Printf("[DEACTIVATE] User ID: %s, Email: %s, Reason: %s, Deletion: %s",
		userID, user.Email, reason, deletionDate.Format(time.RFC3339))

	// Clear any cached user data
	cacheKey := fmt.Sprintf("user:%s", userID.String())
	as.cache.Delete(cacheKey)

	return &DeactivateResponse{
		DeletionDate:      deletionDate,
		DaysUntilDeletion: 30,
		DeviceNoticeToken: deviceNoticeToken, // Return plaintext for frontend localStorage
	}, nil
}

// RestoreAccount restores a deactivated account during the recovery period
//
// This allows users to recover their account within 30 days of deactivation.
// If the account is permanently deleted (after 30 days), this will fail.
//
// Parameters:
//   - userID: UUID of the user to restore
//
// Returns:
//   - error: Any error that occurred (e.g., account not found, not deactivated, or past recovery period)
func (as *AccountService) RestoreAccount(userID uuid.UUID) error {
	// Check if user exists
	var user models.User
	if err := as.db.First(&user, "id = ?", userID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	// Check if account is deactivated
	if user.DeactivatedAt == nil {
		return fmt.Errorf("account is not deactivated")
	}

	// Check if recovery period has expired
	if user.DeletionScheduledAt != nil && time.Now().After(*user.DeletionScheduledAt) {
		return fmt.Errorf("recovery period has expired, account cannot be restored")
	}

	// Restore the account by clearing deactivation timestamps
	if err := as.db.Model(&user).Updates(map[string]interface{}{
		"deactivated_at":        nil,
		"deletion_scheduled_at": nil,
	}).Error; err != nil {
		return fmt.Errorf("failed to restore account: %w", err)
	}

	// Log the restoration
	fmt.Printf("Account restored - User ID: %s\n", userID)

	// Clear any cached data
	cacheKey := fmt.Sprintf("user:%s", userID.String())
	as.cache.Delete(cacheKey)

	return nil
}

// PermanentlyDeleteAccount permanently deletes a user account and all associated data
//
// This should ONLY be called:
// 1. By the cleanup service after the 30-day recovery period
// 2. By admin for immediate deletion (with proper authorization)
//
// WARNING: This operation is IRREVERSIBLE
//
// The deletion process removes:
// - User profile data
// - All user posts and comments
// - All user relationships (follows, blocks)
// - All user sessions
// - All user media files
// - Login attempts and security logs
//
// Parameters:
//   - userID: UUID of the user to delete
//
// Returns:
//   - error: Any error that occurred during deletion
func (as *AccountService) PermanentlyDeleteAccount(userID uuid.UUID) error {
	// Check if user exists
	var user models.User
	if err := as.db.First(&user, "id = ?", userID).Error; err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	// Start a transaction for atomic deletion
	tx := as.db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Delete user relationships (follows)
	if err := tx.Where("follower_id = ? OR following_id = ?", userID, userID).Delete(&models.Follow{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete follows: %w", err)
	}

	// Delete user likes
	if err := tx.Where("user_id = ?", userID).Delete(&models.Like{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete likes: %w", err)
	}

	// Delete user retweets
	if err := tx.Where("user_id = ?", userID).Delete(&models.Retweet{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete retweets: %w", err)
	}

	// Delete user bookmarks
	if err := tx.Where("user_id = ?", userID).Delete(&models.Bookmark{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete bookmarks: %w", err)
	}

	// Delete user notifications
	if err := tx.Where("user_id = ? OR from_user_id = ?", userID, userID).Delete(&models.Notification{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete notifications: %w", err)
	}

	// PHASE 2: Delete media files from storage BEFORE deleting DB records
	// Fetch media records to get file URLs/paths
	var mediaRecords []models.Media
	if err := tx.Where("user_id = ?", userID).Find(&mediaRecords).Error; err != nil {
		log.Printf("[WARN] Failed to fetch media records for user %s: %v", userID, err)
	} else if len(mediaRecords) > 0 {
		log.Printf("[DELETE] Deleting %d media files for user %s", len(mediaRecords), userID)
		as.deleteUserMediaFiles(mediaRecords)
	}

	// Delete user media (DB records)
	if err := tx.Where("user_id = ?", userID).Delete(&models.Media{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete media: %w", err)
	}

	// Delete user posts
	if err := tx.Where("user_id = ?", userID).Delete(&models.Post{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete posts: %w", err)
	}

	// Delete user sessions
	if err := tx.Where("user_id = ?", userID).Delete(&models.Session{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete sessions: %w", err)
	}

	// Delete login attempts
	if err := tx.Where("user_id = ?", userID).Delete(&models.LoginAttempt{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete login attempts: %w", err)
	}

	// Delete user lockouts
	if err := tx.Where("user_id = ?", userID).Delete(&models.UserLockout{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete lockouts: %w", err)
	}

	// Delete verification codes
	if err := tx.Where("user_id = ?", userID).Delete(&models.VerificationCode{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete verification codes: %w", err)
	}

	// PHASE 3: Delete marketplace/billing tables
	// Delete payment methods
	if err := tx.Exec("DELETE FROM payment_methods WHERE user_id = ?", userID).Error; err != nil {
		log.Printf("[WARN] Failed to delete payment_methods for user %s: %v", userID, err)
	}

	// Delete marketplace orders (as buyer or seller) and their items
	if err := tx.Exec("DELETE FROM marketplace_order_items WHERE order_id IN (SELECT id FROM marketplace_orders WHERE buyer_id = ? OR seller_id = ?)", userID, userID).Error; err != nil {
		log.Printf("[WARN] Failed to delete marketplace_order_items for user %s: %v", userID, err)
	}
	if err := tx.Exec("DELETE FROM marketplace_orders WHERE buyer_id = ? OR seller_id = ?", userID, userID).Error; err != nil {
		log.Printf("[WARN] Failed to delete marketplace_orders for user %s: %v", userID, err)
	}

	// Delete subscriptions (as user or creator)
	if err := tx.Exec("DELETE FROM subscriptions WHERE user_id = ? OR creator_id = ?", userID, userID).Error; err != nil {
		log.Printf("[WARN] Failed to delete subscriptions for user %s: %v", userID, err)
	}

	// Delete payment history
	if err := tx.Exec("DELETE FROM payment_history WHERE user_id = ?", userID).Error; err != nil {
		log.Printf("[WARN] Failed to delete payment_history for user %s: %v", userID, err)
	}

	// Finally, delete the user
	if err := tx.Delete(&user).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete user: %w", err)
	}

	// Commit the transaction
	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("failed to commit deletion: %w", err)
	}

	// Clear any cached data
	cacheKey := fmt.Sprintf("user:%s", userID.String())
	as.cache.Delete(cacheKey)

	// Log the permanent deletion
	fmt.Printf("Account permanently deleted - User ID: %s, Email: %s\n", userID, user.Email)

	return nil
}

// deleteUserMediaFiles deletes media files from storage (S3 or local filesystem)
// This is called before deleting media DB records
// Failures are logged but don't stop the deletion process (GDPR compliance priority)
func (as *AccountService) deleteUserMediaFiles(mediaRecords []models.Media) {
	ctx := context.Background()
	useS3 := os.Getenv("USE_S3_STORAGE") != "false"

	if useS3 {
		// S3 deletion
		s3Storage, err := storage.NewS3Storage()
		if err != nil {
			log.Printf("[ERROR] Failed to initialize S3 storage: %v", err)
			return
		}

		for _, media := range mediaRecords {
			// Extract S3 key from URL
			// URL format: https://cloudfront.domain/media/user-id/file.jpg
			key := extractS3KeyFromURL(media.URL)
			if key == "" {
				log.Printf("[WARN] Could not extract S3 key from URL: %s", media.URL)
				continue
			}

			if err := s3Storage.DeleteFile(ctx, key); err != nil {
				log.Printf("[ERROR] Failed to delete S3 file %s: %v", key, err)
			} else {
				log.Printf("[DELETE] S3 file deleted: %s", key)
			}
		}
	} else {
		// Local filesystem deletion
		uploadDir := os.Getenv("STORAGE_PATH")
		if uploadDir == "" {
			uploadDir = "./storage/media"
		}

		for _, media := range mediaRecords {
			// Extract local path from URL
			// URL format: /storage/media/user-id/file.jpg
			localPath := extractLocalPathFromURL(media.URL, uploadDir)
			if localPath == "" {
				log.Printf("[WARN] Could not extract local path from URL: %s", media.URL)
				continue
			}

			if err := os.Remove(localPath); err != nil {
				log.Printf("[ERROR] Failed to delete local file %s: %v", localPath, err)
			} else {
				log.Printf("[DELETE] Local file deleted: %s", localPath)
			}
		}
	}
}

// extractS3KeyFromURL extracts S3 object key from CloudFront/S3 URL
// Example: https://d123.cloudfront.net/media/user-123/file.jpg -> media/user-123/file.jpg
func extractS3KeyFromURL(url string) string {
	parts := strings.Split(url, "/")
	if len(parts) < 4 {
		return ""
	}
	// Find "media" segment and take everything after it
	for i, part := range parts {
		if part == "media" && i+2 < len(parts) {
			return strings.Join(parts[i:], "/")
		}
	}
	return ""
}

// extractLocalPathFromURL extracts filesystem path from local URL
// Example: /storage/media/user-123/file.jpg -> ./storage/media/user-123/file.jpg
func extractLocalPathFromURL(url, uploadDir string) string {
	// URL is relative: /storage/media/user-123/file.jpg
	// Need to convert to absolute: ./storage/media/user-123/file.jpg
	if strings.HasPrefix(url, "/storage/media/") {
		relativePath := strings.TrimPrefix(url, "/storage/media/")
		return filepath.Join(uploadDir, relativePath)
	}
	return ""
}

// GetDeactivatedAccounts retrieves all accounts scheduled for deletion
//
// This is used by the cleanup service to find accounts that should be permanently deleted.
// Returns accounts where:
// - deactivated_at is not null
// - deletion_scheduled_at is in the past
//
// Returns:
//   - []models.User: List of users to be deleted
//   - error: Any error that occurred
func (as *AccountService) GetDeactivatedAccounts() ([]models.User, error) {
	var users []models.User
	now := time.Now()

	err := as.db.Where(
		"deactivated_at IS NOT NULL AND deletion_scheduled_at < ?",
		now,
	).Find(&users).Error

	if err != nil {
		return nil, fmt.Errorf("failed to fetch deactivated accounts: %w", err)
	}

	return users, nil
}

// IsAccountDeactivated checks if an account is currently deactivated
//
// Parameters:
//   - userID: UUID of the user to check
//
// Returns:
//   - bool: true if account is deactivated
//   - *time.Time: scheduled deletion date if deactivated
//   - error: Any error that occurred
func (as *AccountService) IsAccountDeactivated(userID uuid.UUID) (bool, *time.Time, error) {
	var user models.User
	if err := as.db.First(&user, "id = ?", userID).Error; err != nil {
		return false, nil, fmt.Errorf("user not found: %w", err)
	}

	if user.DeactivatedAt == nil {
		return false, nil, nil
	}

	return true, user.DeletionScheduledAt, nil
}

// GetAccountRecoveryInfo returns information about account recovery status
//
// Parameters:
//   - userID: UUID of the user
//
// Returns:
//   - deactivatedAt: When the account was deactivated
//   - deletionScheduledAt: When the account will be permanently deleted
//   - daysRemaining: Number of days remaining in recovery period
//   - error: Any error that occurred
func (as *AccountService) GetAccountRecoveryInfo(userID uuid.UUID) (*time.Time, *time.Time, int, error) {
	var user models.User
	if err := as.db.First(&user, "id = ?", userID).Error; err != nil {
		return nil, nil, 0, fmt.Errorf("user not found: %w", err)
	}

	if user.DeactivatedAt == nil {
		return nil, nil, 0, fmt.Errorf("account is not deactivated")
	}

	// Calculate days remaining
	daysRemaining := 0
	if user.DeletionScheduledAt != nil {
		duration := time.Until(*user.DeletionScheduledAt)
		daysRemaining = int(duration.Hours() / 24)
		if daysRemaining < 0 {
			daysRemaining = 0
		}
	}

	return user.DeactivatedAt, user.DeletionScheduledAt, daysRemaining, nil
}

// RequestAccountRestore initiates passwordless email-based account restore
// 
// SECURITY FEATURES:
// - Anti-enumeration: Always returns success (no email leak)
// - 32-byte cryptographically random token
// - SHA-256 hashed storage (never plaintext)
// - 15-minute expiry
// - Rate limiting (3 requests per 15 minutes per email)
//
// Parameters:
//   - email: User's email address
//   - emailClient: Email service for sending restore link
//
// Returns:
//   - error: Only for system errors (not user errors - anti-enumeration)
func (as *AccountService) RequestAccountRestore(email string, emailClient email.EmailClient) error {
	// Check rate limit BEFORE revealing if user exists
	var user models.User
	err := as.db.Where("email = ?", strings.ToLower(strings.TrimSpace(email))).First(&user).Error
	
	if err == nil {
		// User exists - check rate limit
		if user.RestoreLastRequestedAt != nil {
			timeSinceLastRequest := time.Since(*user.RestoreLastRequestedAt)
			if timeSinceLastRequest < 15*time.Minute && user.RestoreRequestCount >= 3 {
				// Rate limited - but don't tell the user (anti-enumeration)
				log.Printf("[SECURITY] Restore rate limit hit for email: %s", email)
				return nil // Return success to prevent enumeration
			}
		}

		// Check if account is deactivated
		if user.DeactivatedAt == nil {
			// Not deactivated - don't send email, but return success (anti-enumeration)
			log.Printf("[INFO] Restore requested for non-deactivated account: %s", email)
			return nil
		}

		// Check if past recovery deadline
		if user.DeletionScheduledAt != nil && time.Now().After(*user.DeletionScheduledAt) {
			log.Printf("[INFO] Restore requested for expired account: %s", email)
			return nil // Return success to prevent enumeration
		}

		// Generate cryptographically secure random token (32 bytes = 256 bits)
		tokenBytes := make([]byte, 32)
		if _, err := rand.Read(tokenBytes); err != nil {
			return fmt.Errorf("failed to generate secure token: %w", err)
		}
		token := base64.URLEncoding.EncodeToString(tokenBytes)

		// Hash the token with SHA-256 before storing
		hash := sha256.Sum256([]byte(token))
		tokenHash := base64.StdEncoding.EncodeToString(hash[:])

		// Calculate expiry (15 minutes from now)
		expiresAt := time.Now().Add(15 * time.Minute)

		// Update rate limit counter
		now := time.Now()
		requestCount := 1
		if user.RestoreLastRequestedAt != nil && time.Since(*user.RestoreLastRequestedAt) < 15*time.Minute {
			requestCount = user.RestoreRequestCount + 1
		}

		// Save token hash to database
		updates := map[string]interface{}{
			"restore_token_hash":         tokenHash,
			"restore_token_expires_at":   expiresAt,
			"restore_token_used_at":      nil, // Clear any previous usage
			"restore_request_count":      requestCount,
			"restore_last_requested_at":  now,
		}

		if err := as.db.Model(&user).Updates(updates).Error; err != nil {
			return fmt.Errorf("failed to save restore token: %w", err)
		}

		// Send email with restore link
		restoreURL := fmt.Sprintf("http://localhost:5173/restore-account?token=%s", token)
		
		emailBody := fmt.Sprintf(`
<html>
<body>
<h2>Khôi phục tài khoản X-18</h2>
<p>Bạn đã yêu cầu khôi phục tài khoản bị vô hiệu hoá.</p>
<p><strong>Link khôi phục (hiệu lực 15 phút):</strong></p>
<p><a href="%s">Khôi phục tài khoản</a></p>
<p>Hoặc copy link này:</p>
<p>%s</p>
<br>
<p><strong>LƯU Ý BẢO MẬT:</strong></p>
<ul>
<li>Link này chỉ sử dụng được 1 lần</li>
<li>Hiệu lực 15 phút</li>
<li>Không chia sẻ link này với ai</li>
<li>Chúng tôi KHÔNG BAO GIỜ yêu cầu mật khẩu qua email</li>
</ul>
<p>Nếu bạn không yêu cầu khôi phục, vui lòng bỏ qua email này.</p>
</body>
</html>
`, restoreURL, restoreURL)

		if err := emailClient.SendEmail(email, "Khôi phục tài khoản X-18", emailBody, ""); err != nil {
			log.Printf("[ERROR] Failed to send restore email to %s: %v", email, err)
			// Don't return error - still return success to prevent enumeration
		}

		log.Printf("[SUCCESS] Restore token sent to: %s (expires: %s)", email, expiresAt.Format(time.RFC3339))
	}

	// ALWAYS return nil (success) to prevent email enumeration
	// Whether user exists, is deactivated, rate limited, etc.
	return nil
}

// ConfirmAccountRestore completes the restore process using the emailed token
//
// SECURITY FEATURES:
// - Token validation (hash comparison)
// - Expiry check (15 minutes)
// - One-time use enforcement
// - Password strength via bcrypt
// - Session revocation
// - Clears deactivation status
//
// Parameters:
//   - token: The token from email link (plaintext, will be hashed)
//   - newPassword: User's new password (will be bcrypt hashed)
//
// Returns:
//   - error: Validation or system error
func (as *AccountService) ConfirmAccountRestore(token, newPassword string) error {
	// Hash the provided token to compare with stored hash
	hash := sha256.Sum256([]byte(token))
	tokenHash := base64.StdEncoding.EncodeToString(hash[:])

	// Find user by token hash
	var user models.User
	err := as.db.Where("restore_token_hash = ?", tokenHash).First(&user).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return fmt.Errorf("invalid or expired restore token")
		}
		return fmt.Errorf("database error: %w", err)
	}

	// Check if token is expired
	if user.RestoreTokenExpiresAt == nil || time.Now().After(*user.RestoreTokenExpiresAt) {
		return fmt.Errorf("restore token has expired")
	}

	// Check if token was already used
	if user.RestoreTokenUsedAt != nil {
		return fmt.Errorf("restore token has already been used")
	}

	// Validate new password (basic check - add more rules as needed)
	if len(newPassword) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}

	// Hash the new password with bcrypt
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Start transaction for atomic update
	tx := as.db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Update user: set new password, clear deactivation, mark token as used
	now := time.Now()
	updates := map[string]interface{}{
		"password":                string(hashedPassword),
		"deactivated_at":          nil,
		"deletion_scheduled_at":   nil,
		"restore_token_used_at":   now,
		"restore_token_hash":      "", // Clear hash
		"restore_token_expires_at": nil,
	}

	if err := tx.Model(&user).Updates(updates).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to update user: %w", err)
	}

	// Revoke all existing sessions for security
	if err := tx.Where("user_id = ?", user.ID).Delete(&models.Session{}).Error; err != nil {
		log.Printf("[WARN] Failed to revoke sessions for user %s: %v", user.ID, err)
		// Don't fail the restore, just log
	}

	// Commit transaction
	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("failed to commit restore: %w", err)
	}

	// Clear cache
	cacheKey := fmt.Sprintf("user:%s", user.ID.String())
	as.cache.Delete(cacheKey)

	log.Printf("[SUCCESS] Account restored for user: %s (email: %s)", user.ID, user.Email)

	return nil
}
