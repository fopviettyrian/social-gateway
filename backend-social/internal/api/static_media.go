package api

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
)

type StaticMediaHandler struct {
	rootDir string
}

func NewStaticMediaHandler(rootDir string) *StaticMediaHandler {
	return &StaticMediaHandler{
		rootDir: rootDir,
	}
}

// ServeMedia handles media files with HTTP Range support (Safari video fix)
// Safari requires 206 Partial Content responses for video playback
func (h *StaticMediaHandler) ServeMedia(c *fiber.Ctx) error {
	// Get file path from URL params
	filePath := c.Params("*")
	
	// Security: prevent directory traversal
	if strings.Contains(filePath, "..") {
		return c.Status(400).JSON(fiber.Map{"error": "Invalid file path"})
	}

	fullPath := filepath.Join(h.rootDir, filePath)
	
	// Open file
	file, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return c.Status(404).JSON(fiber.Map{"error": "File not found"})
		}
		return c.Status(500).JSON(fiber.Map{"error": "Internal server error"})
	}
	// NOTE: Do NOT use defer file.Close() with SendStream!
	// Fiber's SendStream is async and closes the file after streaming completes.
	// Using defer causes file to close before stream finishes → ERR_CONTENT_LENGTH_MISMATCH

	// Get file info
	stat, err := file.Stat()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "Failed to stat file"})
	}

	fileSize := stat.Size()
	contentType := getContentType(filePath)

	// Set CORS headers for cross-origin requests
	c.Set("Access-Control-Allow-Origin", "*")
	c.Set("Access-Control-Allow-Headers", "Range")
	c.Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
	c.Set("Accept-Ranges", "bytes")
	c.Set("Content-Type", contentType)

	// Check for Range header
	rangeHeader := c.Get("Range")
	if rangeHeader == "" {
		// No Range header - send full file
		c.Set("Content-Length", strconv.FormatInt(fileSize, 10))
		return c.Status(200).SendStream(file)
	}

	// Parse Range header (e.g., "bytes=0-1023")
	rangeValue := strings.TrimPrefix(rangeHeader, "bytes=")
	rangeParts := strings.Split(rangeValue, "-")
	if len(rangeParts) != 2 {
		return c.Status(416).SendString("Invalid Range header")
	}

	var start, end int64
	if rangeParts[0] != "" {
		start, err = parseInt64(rangeParts[0])
		if err != nil {
			return c.Status(416).SendString("Invalid Range start")
		}
	}

	if rangeParts[1] != "" {
		end, err = parseInt64(rangeParts[1])
		if err != nil {
			return c.Status(416).SendString("Invalid Range end")
		}
	} else {
		end = fileSize - 1
	}

	// Validate range
	if start < 0 || end >= fileSize || start > end {
		return c.Status(416).SendString("Range not satisfiable")
	}

	contentLength := end - start + 1

	// Seek to start position
	_, err = file.Seek(start, io.SeekStart)
	if err != nil {
		return c.Status(500).SendString("Failed to seek file")
	}

	// Set headers for 206 Partial Content
	c.Status(206)
	c.Set("Content-Range", formatContentRange(start, end, fileSize))
	c.Set("Content-Length", strconv.FormatInt(contentLength, 10))

	// Send partial content
	return c.SendStream(io.LimitReader(file, contentLength))
}

// Helper function to parse int64 from string
func parseInt64(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

// Helper function to format Content-Range header
func formatContentRange(start, end, total int64) string {
	return "bytes " + strconv.FormatInt(start, 10) + "-" + strconv.FormatInt(end, 10) + "/" + strconv.FormatInt(total, 10)
}

// getContentType returns the appropriate MIME type based on file extension
func getContentType(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".avi":
		return "video/x-msvideo"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}
