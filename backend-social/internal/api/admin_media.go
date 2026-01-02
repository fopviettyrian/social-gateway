package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"custom-backend/internal/database"
	"custom-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type AdminMediaHandler struct {
	db        *database.Database
	uploadDir string
}

func NewAdminMediaHandler(db *database.Database) *AdminMediaHandler {
	uploadDir := os.Getenv("STORAGE_PATH")
	if uploadDir == "" {
		uploadDir = "./storage/media"
	} else {
		uploadDir = filepath.Join(uploadDir, "media")
	}

	return &AdminMediaHandler{
		db:        db,
		uploadDir: uploadDir,
	}
}

// CheckMediaIntegrity проверяет целостность медиа файлов
// GET /api/admin/media/check-integrity
func (h *AdminMediaHandler) CheckMediaIntegrity(c *fiber.Ctx) error {
	var allMedia []models.Media
	if err := h.db.DB.Find(&allMedia).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch media records",
		})
	}

	orphanedRecords := []fiber.Map{}
	missingFiles := []fiber.Map{}

	for _, media := range allMedia {
		// Извлекаем имя файла из URL
		filename := filepath.Base(media.URL)
		
		// Пропускаем S3 URLs (они начинаются с https://)
		if strings.HasPrefix(media.URL, "https://") && !strings.Contains(media.URL, "localhost") {
			continue // S3 файлы не проверяем
		}

		// Проверяем локальный файл
		filePath := filepath.Join(h.uploadDir, filename)
		if _, err := os.Stat(filePath); os.IsNotExist(err) {
			orphanedRecords = append(orphanedRecords, fiber.Map{
				"id":         media.ID,
				"url":        media.URL,
				"type":       media.Type,
				"user_id":    media.UserID,
				"post_id":    media.PostID,
				"created_at": media.CreatedAt,
				"filename":   filename,
			})
		}
	}

	// Проверяем файлы без записей в БД
	files, err := os.ReadDir(h.uploadDir)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to read storage directory",
		})
	}

	for _, file := range files {
		if file.IsDir() || file.Name() == "app.db" {
			continue
		}

		// Пропускаем thumbnail файлы и временные файлы
		if strings.HasPrefix(file.Name(), "thumb_") || strings.HasPrefix(file.Name(), "temp_") {
			continue
		}

		// Извлекаем UUID из имени файла
		baseName := strings.TrimSuffix(file.Name(), filepath.Ext(file.Name()))
		
		// Проверяем есть ли запись в БД
		var count int64
		h.db.DB.Model(&models.Media{}).Where("url LIKE ?", "%"+file.Name()).Count(&count)
		
		if count == 0 {
			fileInfo, _ := file.Info()
			missingFiles = append(missingFiles, fiber.Map{
				"filename":   file.Name(),
				"size_bytes": fileInfo.Size(),
				"modified":   fileInfo.ModTime(),
				"uuid":       baseName,
			})
		}
	}

	return c.JSON(fiber.Map{
		"total_media_records": len(allMedia),
		"orphaned_records":    len(orphanedRecords),
		"missing_files":       len(missingFiles),
		"details": fiber.Map{
			"orphaned_db_records": orphanedRecords,
			"files_without_db":    missingFiles,
		},
	})
}

// CleanupOrphanedMedia удаляет записи из БД для несуществующих файлов
// DELETE /api/admin/media/cleanup-orphaned
func (h *AdminMediaHandler) CleanupOrphanedMedia(c *fiber.Ctx) error {
	dryRun := c.QueryBool("dry_run", true) // По умолчанию dry run

	var allMedia []models.Media
	if err := h.db.DB.Find(&allMedia).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch media records",
		})
	}

	orphanedIDs := []uuid.UUID{}
	orphanedDetails := []fiber.Map{}

	for _, media := range allMedia {
		filename := filepath.Base(media.URL)
		
		// Пропускаем S3 URLs
		if strings.HasPrefix(media.URL, "https://") && !strings.Contains(media.URL, "localhost") {
			continue
		}

		filePath := filepath.Join(h.uploadDir, filename)
		if _, err := os.Stat(filePath); os.IsNotExist(err) {
			orphanedIDs = append(orphanedIDs, media.ID)
			orphanedDetails = append(orphanedDetails, fiber.Map{
				"id":       media.ID,
				"url":      media.URL,
				"type":     media.Type,
				"user_id":  media.UserID,
				"post_id":  media.PostID,
				"filename": filename,
			})
		}
	}

	if len(orphanedIDs) == 0 {
		return c.JSON(fiber.Map{
			"message": "No orphaned media records found",
			"deleted": 0,
		})
	}

	if !dryRun {
		// Реальное удаление
		result := h.db.DB.Where("id IN ?", orphanedIDs).Delete(&models.Media{})
		if result.Error != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to delete orphaned records",
			})
		}

		return c.JSON(fiber.Map{
			"message":          "Orphaned media records deleted",
			"deleted":          result.RowsAffected,
			"deleted_records":  orphanedDetails,
		})
	}

	// Dry run - только показываем что будет удалено
	return c.JSON(fiber.Map{
		"message":     "DRY RUN - No changes made. Set ?dry_run=false to actually delete",
		"would_delete": len(orphanedIDs),
		"records":      orphanedDetails,
	})
}

// CleanupUnusedFiles удаляет файлы без записей в БД
// DELETE /api/admin/media/cleanup-unused-files
func (h *AdminMediaHandler) CleanupUnusedFiles(c *fiber.Ctx) error {
	dryRun := c.QueryBool("dry_run", true)

	files, err := os.ReadDir(h.uploadDir)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to read storage directory",
		})
	}

	unusedFiles := []string{}
	deletedFiles := []fiber.Map{}

	for _, file := range files {
		if file.IsDir() || file.Name() == "app.db" {
			continue
		}

		// Пропускаем thumbnail и temp файлы
		if strings.HasPrefix(file.Name(), "thumb_") || strings.HasPrefix(file.Name(), "temp_") {
			continue
		}

		// Проверяем есть ли запись в БД
		var count int64
		h.db.DB.Model(&models.Media{}).Where("url LIKE ?", "%"+file.Name()).Count(&count)
		
		if count == 0 {
			unusedFiles = append(unusedFiles, file.Name())
			fileInfo, _ := file.Info()
			deletedFiles = append(deletedFiles, fiber.Map{
				"filename":   file.Name(),
				"size_bytes": fileInfo.Size(),
				"path":       filepath.Join(h.uploadDir, file.Name()),
			})

			if !dryRun {
				// Реальное удаление файла
				filePath := filepath.Join(h.uploadDir, file.Name())
				if err := os.Remove(filePath); err != nil {
					fmt.Printf("Warning: Failed to delete file %s: %v\n", file.Name(), err)
				}
			}
		}
	}

	if len(unusedFiles) == 0 {
		return c.JSON(fiber.Map{
			"message": "No unused files found",
			"deleted": 0,
		})
	}

	if !dryRun {
		return c.JSON(fiber.Map{
			"message":       "Unused files deleted",
			"deleted":       len(unusedFiles),
			"deleted_files": deletedFiles,
		})
	}

	return c.JSON(fiber.Map{
		"message":      "DRY RUN - No changes made. Set ?dry_run=false to actually delete",
		"would_delete": len(unusedFiles),
		"files":        deletedFiles,
	})
}

// GetMediaByID получает информацию о конкретном медиа файле (расширенная версия для админа)
// GET /api/admin/media/:id
func (h *AdminMediaHandler) GetMediaByID(c *fiber.Ctx) error {
	mediaID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid media ID",
		})
	}

	var media models.Media
	if err := h.db.DB.Preload("User").First(&media, mediaID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Media not found in database",
		})
	}

	filename := filepath.Base(media.URL)
	filePath := filepath.Join(h.uploadDir, filename)
	
	fileExists := false
	var fileSize int64
	if stat, err := os.Stat(filePath); err == nil {
		fileExists = true
		fileSize = stat.Size()
	}

	// Проверяем связанный пост
	var postInfo *fiber.Map
	if media.PostID != nil {
		var post models.Post
		if err := h.db.DB.Select("id", "user_id", "content", "is_deleted").First(&post, media.PostID).Error; err == nil {
			postInfo = &fiber.Map{
				"id":         post.ID,
				"user_id":    post.UserID,
				"content":    post.Content,
				"is_deleted": post.IsDeleted,
			}
		}
	}

	return c.JSON(fiber.Map{
		"media":       media,
		"file_exists": fileExists,
		"file_size":   fileSize,
		"file_path":   filePath,
		"post":        postInfo,
	})
}

// DeleteMediaByID удаляет конкретный медиа файл (форсировано, даже если прикреплён к посту)
// DELETE /api/admin/media/:id
func (h *AdminMediaHandler) DeleteMediaByID(c *fiber.Ctx) error {
	mediaID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid media ID",
		})
	}

	force := c.QueryBool("force", false)

	var media models.Media
	if err := h.db.DB.First(&media, mediaID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Media not found",
		})
	}

	// Проверяем, прикреплён ли к посту
	if media.PostID != nil && !force {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":   "Media is attached to a post. Use ?force=true to delete anyway",
			"post_id": media.PostID,
		})
	}

	// Удаляем файл
	filename := filepath.Base(media.URL)
	
	if !strings.HasPrefix(media.URL, "https://") || strings.Contains(media.URL, "localhost") {
		// Локальный файл
		filePath := filepath.Join(h.uploadDir, filename)
		if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
			fmt.Printf("Warning: Failed to delete file %s: %v\n", filename, err)
		}

		// Удаляем thumbnail если есть
		if media.ThumbnailURL != "" {
			thumbFilename := filepath.Base(media.ThumbnailURL)
			thumbPath := filepath.Join(h.uploadDir, thumbFilename)
			os.Remove(thumbPath)
		}
	}

	// Удаляем из БД
	if err := h.db.DB.Delete(&media).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete media record",
		})
	}

	return c.JSON(fiber.Map{
		"message":   "Media deleted successfully",
		"media_id":  mediaID,
		"was_attached_to_post": media.PostID != nil,
	})
}

// GetStorageStats получает статистику хранилища
// GET /api/admin/media/stats
func (h *AdminMediaHandler) GetStorageStats(c *fiber.Ctx) error {
	var stats struct {
		TotalMediaRecords int64
		ImageCount        int64
		VideoCount        int64
		DocumentCount     int64
		GIFCount          int64
	}

	h.db.DB.Model(&models.Media{}).Count(&stats.TotalMediaRecords)
	h.db.DB.Model(&models.Media{}).Where("type = ?", "image").Count(&stats.ImageCount)
	h.db.DB.Model(&models.Media{}).Where("type = ?", "video").Count(&stats.VideoCount)
	h.db.DB.Model(&models.Media{}).Where("type = ?", "document").Count(&stats.DocumentCount)
	h.db.DB.Model(&models.Media{}).Where("type = ?", "gif").Count(&stats.GIFCount)

	// Подсчитываем размер файлов
	var totalSize int64
	files, err := os.ReadDir(h.uploadDir)
	if err == nil {
		for _, file := range files {
			if !file.IsDir() {
				info, _ := file.Info()
				totalSize += info.Size()
			}
		}
	}

	return c.JSON(fiber.Map{
		"database_records": stats,
		"storage": fiber.Map{
			"total_files": len(files),
			"total_size_bytes": totalSize,
			"total_size_mb": float64(totalSize) / (1024 * 1024),
			"storage_path": h.uploadDir,
		},
	})
}
