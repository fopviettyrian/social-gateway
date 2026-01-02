package api

import (
	"fmt"
	"log"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/pkg/email"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type VerificationHandler struct {
	db           *database.Database
	emailService email.EmailClient
}

func NewVerificationHandler(db *database.Database, emailService email.EmailClient) *VerificationHandler {
	return &VerificationHandler{
		db:           db,
		emailService: emailService,
	}
}

// SubmitVerificationRequest представляет запрос на подачу заявки
type SubmitVerificationRequest struct {
	FullLegalName             string                 `json:"full_legal_name"`
	TaxIDNumber               string                 `json:"tax_id_number"`
	DateOfBirth               string                 `json:"date_of_birth"` // YYYY-MM-DD
	Country                   string                 `json:"country"`
	City                      string                 `json:"city"`
	Address                   string                 `json:"address"`
	PostalCode                string                 `json:"postal_code"`
	BusinessType              string                 `json:"business_type"` // individual, company
	CompanyName               string                 `json:"company_name"`
	CompanyRegistrationNumber string                 `json:"company_registration_number"`
	BankAccountInfo           map[string]interface{} `json:"bank_account_info"`
	PassportDocumentURL       string                 `json:"passport_document_url"`
	TaxIDDocumentURL          string                 `json:"tax_id_document_url"`
	BankStatementURL          string                 `json:"bank_statement_url"`
	SelfiePhotoURL            string                 `json:"selfie_photo_url"`
	BusinessLicenseURL        string                 `json:"business_license_url"`
}

// SubmitVerification обрабатывает подачу заявки на верификацию продавца
// POST /api/verification/submit
func (h *VerificationHandler) SubmitVerification(c *fiber.Ctx) error {
	// Безопасное извлечение userID с проверкой типа
	userIDRaw := c.Locals("userID")
	if userIDRaw == nil {
		log.Printf("[SubmitVerification] ❌ ERROR: No userID in context - JWT middleware not applied to this route")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - authentication required",
		})
	}

	userID, ok := userIDRaw.(uuid.UUID)
	if !ok {
		log.Printf("[SubmitVerification] ❌ ERROR: userID type assertion failed - got type %T, expected uuid.UUID", userIDRaw)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error - invalid user ID type",
		})
	}
	
	log.Printf("[SubmitVerification] ✅ User %s submitting verification", userID)

	// Проверяем есть ли уже активная заявка
	var existingVerification models.SellerVerification
	err := h.db.DB.Where("user_id = ? AND status IN (?, ?)",
		userID, models.VerificationStatusPending, models.VerificationStatusResubmitted).
		First(&existingVerification).Error

	if err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error":           "You already have a pending verification request",
			"verification_id": existingVerification.ID,
		})
	}

	var req SubmitVerificationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Валидация обязательных полей
	if req.FullLegalName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Full legal name is required",
		})
	}
	if req.PassportDocumentURL == "" || req.SelfiePhotoURL == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Passport and selfie documents are required",
		})
	}
	if req.BusinessType != models.BusinessTypeIndividual && req.BusinessType != models.BusinessTypeCompany {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Business type must be 'individual' or 'company'",
		})
	}

	// Парсим дату рождения
	var dateOfBirth *time.Time
	if req.DateOfBirth != "" {
		dob, err := time.Parse("2006-01-02", req.DateOfBirth)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid date of birth format. Use YYYY-MM-DD",
			})
		}
		dateOfBirth = &dob
	}

	// Создаем заявку
	verification := models.SellerVerification{
		ID:                        uuid.New(),
		UserID:                    userID,
		Status:                    models.VerificationStatusPending,
		FullLegalName:             req.FullLegalName,
		TaxIDNumber:               stringOrNil(req.TaxIDNumber),
		DateOfBirth:               dateOfBirth,
		Country:                   stringOrNil(req.Country),
		City:                      stringOrNil(req.City),
		Address:                   stringOrNil(req.Address),
		PostalCode:                stringOrNil(req.PostalCode),
		BusinessType:              req.BusinessType,
		CompanyName:               stringOrNil(req.CompanyName),
		CompanyRegistrationNumber: stringOrNil(req.CompanyRegistrationNumber),
		BankAccountInfo:           req.BankAccountInfo,
		PassportDocumentURL:       stringOrNil(req.PassportDocumentURL),
		TaxIDDocumentURL:          stringOrNil(req.TaxIDDocumentURL),
		BankStatementURL:          stringOrNil(req.BankStatementURL),
		SelfiePhotoURL:            stringOrNil(req.SelfiePhotoURL),
		BusinessLicenseURL:        stringOrNil(req.BusinessLicenseURL),
		SubmittedAt:               time.Now(),
		UpdatedAt:                 time.Now(),
	}

	if err := h.db.DB.Table("seller_verifications").Create(&verification).Error; err != nil {
		log.Printf("[SubmitVerification] ❌ Error creating verification for user %s: %v", userID, err)
		log.Printf("[SubmitVerification] Verification data: FullLegalName=%s, BusinessType=%s, PassportURL=%s, SelfieURL=%s",
			verification.FullLegalName, verification.BusinessType,
			func() string {
				if verification.PassportDocumentURL != nil {
					return *verification.PassportDocumentURL
				}
				return "nil"
			}(),
			func() string {
				if verification.SelfiePhotoURL != nil {
					return *verification.SelfiePhotoURL
				}
				return "nil"
			}(),
		)

		// Проверяем specific errors
		errorMsg := "Failed to submit verification"
		if err.Error() != "" {
			log.Printf("[SubmitVerification] Database error details: %s", err.Error())
			// Если ошибка связана с constraint
			if contains(err.Error(), "unique") || contains(err.Error(), "duplicate") {
				errorMsg = "You already have a verification request with this status"
			}
		}

		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   errorMsg,
			"details": err.Error(),
		})
	}

	// Обновляем статус пользователя
	if err := h.db.DB.Table("users").Where("id = ?", userID).
		Updates(map[string]interface{}{
			"verification_status": models.VerificationStatusPending,
		}).Error; err != nil {
		log.Printf("[SubmitVerification] Warning: failed to update user status: %v", err)
	}

	log.Printf("[SubmitVerification] ✅ Verification %s submitted successfully for user %s", verification.ID, userID)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"success":      true,
		"verification": verification,
		"message":      "Verification request submitted successfully",
	})
}

// contains проверяет содержит ли строка подстроку (case-insensitive)
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) &&
		(s[:len(substr)] == substr || s[len(s)-len(substr):] == substr ||
			findSubstring(s, substr)))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// GetMyVerificationStatus возвращает статус верификации текущего пользователя
// GET /api/verification/status
func (h *VerificationHandler) GetMyVerificationStatus(c *fiber.Ctx) error {
	// Безопасное извлечение userID с проверкой типа
	userIDRaw := c.Locals("userID")
	if userIDRaw == nil {
		log.Printf("❌ [GetMyVerificationStatus] ERROR: No userID in context - JWT middleware not applied")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - authentication required",
		})
	}

	userID, ok := userIDRaw.(uuid.UUID)
	if !ok {
		log.Printf("❌ [GetMyVerificationStatus] ERROR: userID type assertion failed - got type %T", userIDRaw)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error - invalid user ID type",
		})
	}
	
	log.Printf("🔍 [GetMyVerificationStatus] ========== START ==========")
	log.Printf("🔍 [GetMyVerificationStatus] User ID from context: %s", userID)

	// Проверяем количество записей для этого пользователя
	var count int64
	if err := h.db.DB.Table("seller_verifications").Where("user_id = ?", userID).Count(&count).Error; err != nil {
		log.Printf("❌ [GetMyVerificationStatus] Error counting verifications: %v", err)
	} else {
		log.Printf("📊 [GetMyVerificationStatus] Total verifications for user %s: %d", userID, count)
	}

	// Пытаемся получить последнюю заявку
	var verification models.SellerVerification
	log.Printf("🔍 [GetMyVerificationStatus] Executing query: SELECT * FROM seller_verifications WHERE user_id = '%s' ORDER BY submitted_at DESC LIMIT 1", userID)

	err := h.db.DB.Table("seller_verifications").Where("user_id = ?", userID).
		Order("submitted_at DESC").
		First(&verification).Error

	if err != nil {
		log.Printf("❌ [GetMyVerificationStatus] No verification found for user %s", userID)
		log.Printf("❌ [GetMyVerificationStatus] Error details: %v", err)
		log.Printf("🔍 [GetMyVerificationStatus] ========== END (no verification) ==========")

		// Нет заявок
		return c.JSON(fiber.Map{
			"has_verification": false,
			"status":           nil,
		})
	}

	log.Printf("✅ [GetMyVerificationStatus] Verification found!")
	log.Printf("✅ [GetMyVerificationStatus] Verification ID: %s", verification.ID)
	log.Printf("✅ [GetMyVerificationStatus] Status: %s", verification.Status)
	log.Printf("✅ [GetMyVerificationStatus] Submitted at: %v", verification.SubmittedAt)
	log.Printf("✅ [GetMyVerificationStatus] Full legal name: %s", verification.FullLegalName)
	log.Printf("✅ [GetMyVerificationStatus] Business type: %s", verification.BusinessType)

	if verification.ReviewedAt != nil {
		log.Printf("✅ [GetMyVerificationStatus] Reviewed at: %v", *verification.ReviewedAt)
	}
	if verification.ReviewedBy != nil {
		log.Printf("✅ [GetMyVerificationStatus] Reviewed by: %s", *verification.ReviewedBy)
	}
	if verification.RejectionReason != nil {
		log.Printf("✅ [GetMyVerificationStatus] Rejection reason: %s", *verification.RejectionReason)
	}

	log.Printf("🔍 [GetMyVerificationStatus] ========== END (verification found) ==========")

	return c.JSON(fiber.Map{
		"has_verification": true,
		"verification":     verification,
	})
}

// GetAllVerifications возвращает список всех заявок (только для админов)
// GET /api/admin/verifications?status=pending
func (h *VerificationHandler) GetAllVerifications(c *fiber.Ctx) error {
	statusFilter := c.Query("status", "")
	limit := c.QueryInt("limit", 50)
	offset := c.QueryInt("offset", 0)

	query := `
		SELECT 
			sv.*,
			u.username,
			u.display_name,
			u.email,
			u.avatar_url,
			reviewer.username as reviewer_username,
			reviewer.display_name as reviewer_display_name
		FROM seller_verifications sv
		JOIN users u ON sv.user_id = u.id
		LEFT JOIN users reviewer ON sv.reviewed_by = reviewer.id
	`

	var args []interface{}
	if statusFilter != "" {
		query += " WHERE sv.status = $1"
		args = append(args, statusFilter)
		query += " ORDER BY sv.submitted_at DESC LIMIT $2 OFFSET $3"
		args = append(args, limit, offset)
	} else {
		query += " ORDER BY sv.submitted_at DESC LIMIT $1 OFFSET $2"
		args = append(args, limit, offset)
	}

	var verifications []models.SellerVerificationWithUser
	if err := h.db.DB.Raw(query, args...).Scan(&verifications).Error; err != nil {
		log.Printf("[GetAllVerifications] Error: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch verifications",
		})
	}

	// Получаем общее количество
	var total int64
	countQuery := "SELECT COUNT(*) FROM seller_verifications"
	if statusFilter != "" {
		countQuery += " WHERE status = ?"
		h.db.DB.Raw(countQuery, statusFilter).Count(&total)
	} else {
		h.db.DB.Raw(countQuery).Count(&total)
	}

	return c.JSON(fiber.Map{
		"verifications": verifications,
		"total":         total,
		"limit":         limit,
		"offset":        offset,
	})
}

// GetVerificationDetails возвращает детали конкретной заявки (только для админов)
// GET /api/admin/verifications/:id
func (h *VerificationHandler) GetVerificationDetails(c *fiber.Ctx) error {
	verificationID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid verification ID",
		})
	}

	query := `
		SELECT 
			sv.*,
			u.username,
			u.display_name,
			u.email,
			u.avatar_url,
			reviewer.username as reviewer_username,
			reviewer.display_name as reviewer_display_name
		FROM seller_verifications sv
		JOIN users u ON sv.user_id = u.id
		LEFT JOIN users reviewer ON sv.reviewed_by = reviewer.id
		WHERE sv.id = $1
	`

	var verification models.SellerVerificationWithUser
	if err := h.db.DB.Raw(query, verificationID).Scan(&verification).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Verification not found",
		})
	}

	return c.JSON(verification)
}

// ApproveVerificationRequest представляет запрос на одобрение
type ApproveVerificationRequest struct {
	AdminNotes string `json:"admin_notes"`
}

// ApproveVerification одобряет заявку на верификацию (только для админов)
// PATCH /api/admin/verifications/:id/approve
func (h *VerificationHandler) ApproveVerification(c *fiber.Ctx) error {
	// Безопасное извлечение userID с проверкой типа
	adminIDRaw := c.Locals("userID")
	if adminIDRaw == nil {
		log.Printf("❌ [ApproveVerification] ERROR: No userID in context")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - authentication required",
		})
	}

	adminID, ok := adminIDRaw.(uuid.UUID)
	if !ok {
		log.Printf("❌ [ApproveVerification] ERROR: userID type assertion failed - got type %T", adminIDRaw)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error - invalid user ID type",
		})
	}

	verificationID, err := uuid.Parse(c.Params("id"))

	log.Printf("🔍 [ApproveVerification] ========== START ==========")
	log.Printf("🔍 [ApproveVerification] Admin ID: %s", adminID)
	log.Printf("🔍 [ApproveVerification] Verification ID from params: %s", c.Params("id"))

	if err != nil {
		log.Printf("❌ [ApproveVerification] Invalid verification ID: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid verification ID",
		})
	}
	log.Printf("✅ [ApproveVerification] Parsed verification ID: %s", verificationID)

	var req ApproveVerificationRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("⚠️ [ApproveVerification] No admin notes provided in request body")
		req.AdminNotes = ""
	} else {
		log.Printf("📝 [ApproveVerification] Admin notes: %s", req.AdminNotes)
	}

	// Получаем заявку
	log.Printf("🔍 [ApproveVerification] Fetching verification from DB...")
	var verification models.SellerVerification
	if err := h.db.DB.Table("seller_verifications").Where("id = ?", verificationID).First(&verification).Error; err != nil {
		log.Printf("❌ [ApproveVerification] Verification not found: %v", err)
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Verification not found",
		})
	}
	log.Printf("✅ [ApproveVerification] Verification found - User ID: %s, Current status: %s", verification.UserID, verification.Status)

	// Проверяем что заявка еще не обработана
	if verification.Status == models.VerificationStatusApproved {
		log.Printf("⚠️ [ApproveVerification] Verification already approved!")
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Verification already approved",
		})
	}

	now := time.Now()

	// Обновляем заявку
	updates := map[string]interface{}{
		"status":      models.VerificationStatusApproved,
		"reviewed_by": adminID,
		"reviewed_at": now,
		"updated_at":  now,
	}
	if req.AdminNotes != "" {
		updates["admin_notes"] = req.AdminNotes
	}

	log.Printf("🔄 [ApproveVerification] Updating verification in DB with status=approved...")
	if err := h.db.DB.Table("seller_verifications").Where("id = ?", verification.ID).Updates(updates).Error; err != nil {
		log.Printf("❌ [ApproveVerification] Error updating verification: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to approve verification",
		})
	}
	log.Printf("✅ [ApproveVerification] Verification updated successfully in DB")

	// Обновляем статус пользователя
	log.Printf("🔄 [ApproveVerification] Updating user status for user %s...", verification.UserID)
	userUpdates := map[string]interface{}{
		"is_verified_seller":  true,
		"seller_verified_at":  now,
		"verification_status": models.VerificationStatusApproved,
	}
	log.Printf("🔍 [ApproveVerification] User updates: is_verified_seller=true, verification_status=approved")

	if err := h.db.DB.Table("users").Where("id = ?", verification.UserID).Updates(userUpdates).Error; err != nil {
		log.Printf("❌ [ApproveVerification] Error updating user: %v", err)
		log.Printf("❌ [ApproveVerification] This is CRITICAL - user won't be marked as verified!")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update user status",
		})
	}
	log.Printf("✅ [ApproveVerification] User status updated successfully in DB")

	// Получаем информацию о пользователе для отправки email
	log.Printf("🔍 [ApproveVerification] Fetching user details for notifications...")
	var user models.User
	if err := h.db.DB.First(&user, verification.UserID).Error; err == nil {
		log.Printf("✅ [ApproveVerification] User found: %s (%s)", user.DisplayName, user.Email)

		// Отправляем email уведомление
		log.Printf("📧 [ApproveVerification] Sending approval email to %s...", user.Email)
		go h.sendVerificationApprovedEmail(user)

		// Создаем уведомление в системе
		log.Printf("🔔 [ApproveVerification] Creating in-app notification...")
		notification := models.Notification{
			ID:        uuid.New(),
			UserID:    user.ID,
			Type:      "seller_verification_approved",
			CreatedAt: time.Now(),
		}
		if err := h.db.DB.Create(&notification).Error; err != nil {
			log.Printf("⚠️ [ApproveVerification] Failed to create notification: %v", err)
		} else {
			log.Printf("✅ [ApproveVerification] In-app notification created")
		}
	} else {
		log.Printf("⚠️ [ApproveVerification] Failed to fetch user for notifications: %v", err)
	}

	log.Printf("✅ [ApproveVerification] ========== APPROVAL COMPLETE ==========")
	log.Printf("✅ [ApproveVerification] Verification %s approved by admin %s", verificationID, adminID)
	log.Printf("✅ [ApproveVerification] User %s is now a verified seller", verification.UserID)

	return c.JSON(fiber.Map{
		"success": true,
		"message": "Verification approved successfully",
	})
}

// RejectVerificationRequest представляет запрос на отклонение
type RejectVerificationRequest struct {
	Reason     string `json:"reason"`
	AdminNotes string `json:"admin_notes"`
}

// RejectVerification отклоняет заявку на верификацию (только для админов)
// PATCH /api/admin/verifications/:id/reject
func (h *VerificationHandler) RejectVerification(c *fiber.Ctx) error {
	// Безопасное извлечение userID с проверкой типа
	adminIDRaw := c.Locals("userID")
	if adminIDRaw == nil {
		log.Printf("❌ [RejectVerification] ERROR: No userID in context")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - authentication required",
		})
	}

	adminID, ok := adminIDRaw.(uuid.UUID)
	if !ok {
		log.Printf("❌ [RejectVerification] ERROR: userID type assertion failed - got type %T", adminIDRaw)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Internal server error - invalid user ID type",
		})
	}

	verificationID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid verification ID",
		})
	}

	var req RejectVerificationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.Reason == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Rejection reason is required",
		})
	}

	// Получаем заявку
	var verification models.SellerVerification
	if err := h.db.DB.Table("seller_verifications").Where("id = ?", verificationID).First(&verification).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Verification not found",
		})
	}

	now := time.Now()

	// Обновляем заявку
	updates := map[string]interface{}{
		"status":           models.VerificationStatusRejected,
		"reviewed_by":      adminID,
		"reviewed_at":      now,
		"rejection_reason": req.Reason,
		"updated_at":       now,
	}
	if req.AdminNotes != "" {
		updates["admin_notes"] = req.AdminNotes
	}

	if err := h.db.DB.Table("seller_verifications").Where("id = ?", verification.ID).Updates(updates).Error; err != nil {
		log.Printf("[RejectVerification] Error updating verification: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to reject verification",
		})
	}

	// Обновляем статус пользователя
	if err := h.db.DB.Table("users").Where("id = ?", verification.UserID).
		Updates(map[string]interface{}{
			"verification_status": models.VerificationStatusRejected,
		}).Error; err != nil {
		log.Printf("[RejectVerification] Error updating user: %v", err)
	}

	// Получаем информацию о пользователе для отправки email
	var user models.User
	if err := h.db.DB.First(&user, verification.UserID).Error; err == nil {
		// Отправляем email уведомление
		go h.sendVerificationRejectedEmail(user, req.Reason)

		// Создаем уведомление в системе
		notification := models.Notification{
			ID:        uuid.New(),
			UserID:    user.ID,
			Type:      "seller_verification_rejected",
			CreatedAt: time.Now(),
		}
		h.db.DB.Create(&notification)
	}

	log.Printf("[RejectVerification] ❌ Verification %s rejected by admin %s", verificationID, adminID)

	return c.JSON(fiber.Map{
		"success": true,
		"message": "Verification rejected",
	})
}

// sendVerificationApprovedEmail отправляет email о подтверждении верификации
func (h *VerificationHandler) sendVerificationApprovedEmail(user models.User) {
	if h.emailService == nil {
		log.Printf("[Email] Email service not configured, skipping email")
		return
	}

	subject := "🎉 Ваша верификация продавца одобрена!"
	htmlBody := fmt.Sprintf(`
		<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto;">
			<h2 style="color: #10b981;">Поздравляем, %s!</h2>
			<p>Ваша заявка на верификацию продавца была одобрена.</p>
			<p>Теперь вы можете создавать и продавать товары на нашем маркетплейсе.</p>
			<div style="background-color: #f3f4f6; padding: 20px; border-radius: 8px; margin: 20px 0;">
				<p style="margin: 0;"><strong>✅ Статус:</strong> Верифицированный продавец</p>
			</div>
			<a href="https://social.tyriantrade.com/marketplace" 
			   style="display: inline-block; background-color: #A06AFF; color: white; padding: 12px 24px; text-decoration: none; border-radius: 8px; margin-top: 20px;">
				Создать товар
			</a>
			<p style="color: #6b7280; font-size: 14px; margin-top: 30px;">
				С уважением,<br>
				Команда TyrianTrade
			</p>
		</div>
	`, user.DisplayName)

	textBody := fmt.Sprintf(`
Поздравляем, %s!

Ваша заявка на верификацию продавца была одобрена.
Теперь вы можете создавать и продавать товары на нашем маркетплейсе.

✅ Статус: Верифицированный продавец

Создать товар: https://social.tyriantrade.com/marketplace

С уважением,
Команда TyrianTrade
`, user.DisplayName)

	if err := h.emailService.SendEmail(user.Email, subject, htmlBody, textBody); err != nil {
		log.Printf("[Email] Failed to send verification approved email: %v", err)
	} else {
		log.Printf("[Email] ✅ Sent verification approved email to %s", user.Email)
	}
}

// sendVerificationRejectedEmail отправляет email об отклонении верификации
func (h *VerificationHandler) sendVerificationRejectedEmail(user models.User, reason string) {
	if h.emailService == nil {
		log.Printf("[Email] Email service not configured, skipping email")
		return
	}

	subject := "Ваша заявка на верификацию требует доработки"
	htmlBody := fmt.Sprintf(`
		<div style="font-family: Arial, sans-serif; max-width: 600px; margin: 0 auto;">
			<h2 style="color: #ef4444;">Требуется доработка</h2>
			<p>Здравствуйте, %s!</p>
			<p>К сожалению, ваша заявка на верификацию продавца была отклонена.</p>
			<div style="background-color: #fef2f2; border-left: 4px solid #ef4444; padding: 15px; margin: 20px 0;">
				<p style="margin: 0; color: #991b1b;"><strong>Причина:</strong></p>
				<p style="margin: 10px 0 0 0; color: #991b1b;">%s</p>
			</div>
			<p>Вы можете подать заявку повторно после устранения указанных замечаний.</p>
			<a href="https://social.tyriantrade.com/marketplace" 
			   style="display: inline-block; background-color: #6b7280; color: white; padding: 12px 24px; text-decoration: none; border-radius: 8px; margin-top: 20px;">
				Повторная подача
			</a>
			<p style="color: #6b7280; font-size: 14px; margin-top: 30px;">
				С уважением,<br>
				Команда TyrianTrade
			</p>
		</div>
	`, user.DisplayName, reason)

	textBody := fmt.Sprintf(`
Здравствуйте, %s!

К сожалению, ваша заявка на верификацию продавца была отклонена.

Причина: %s

Вы можете подать заявку повторно после устранения указанных замечаний.

Повторная подача: https://social.tyriantrade.com/marketplace

С уважением,
Команда TyrianTrade
`, user.DisplayName, reason)

	if err := h.emailService.SendEmail(user.Email, subject, htmlBody, textBody); err != nil {
		log.Printf("[Email] Failed to send verification rejected email: %v", err)
	} else {
		log.Printf("[Email] ✅ Sent verification rejected email to %s", user.Email)
	}
}

// stringOrNil возвращает указатель на строку или nil если строка пустая
func stringOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
