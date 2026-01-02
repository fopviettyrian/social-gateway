package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

// ProductsHandler handles marketplace products endpoints
type ProductsHandler struct {
	db *sql.DB
}

// NewProductsHandler creates a new products handler
func NewProductsHandler(db *sql.DB) *ProductsHandler {
	return &ProductsHandler{
		db: db,
	}
}

// Product represents a marketplace product
type Product struct {
	ID                 string                 `json:"id"`
	SellerID           string                 `json:"sellerId"`
	Name               string                 `json:"name"`
	Slug               string                 `json:"slug,omitempty"`
	Description        string                 `json:"description,omitempty"`
	ShortDescription   string                 `json:"shortDescription,omitempty"`
	Price              int64                  `json:"price"` // in cents
	CompareAtPrice     int64                  `json:"compareAtPrice,omitempty"`
	DiscountPercentage int                    `json:"discountPercentage,omitempty"`
	Images             []string               `json:"images"`
	ThumbnailURL       string                 `json:"thumbnailUrl,omitempty"`
	Category           string                 `json:"category"`
	Type               string                 `json:"type"` // digital or physical
	Tags               []string               `json:"tags,omitempty"`
	Stock              int                    `json:"stock"`
	UnlimitedStock     bool                   `json:"unlimitedStock"`
	ViewsCount         int                    `json:"viewsCount"`
	SalesCount         int                    `json:"salesCount"`
	Rating             float64                `json:"rating"`
	ReviewsCount       int                    `json:"reviewsCount"`
	FavoritesCount     int                    `json:"favoritesCount"`
	Status             string                 `json:"status"` // active, draft, archived
	Metadata           map[string]interface{} `json:"metadata,omitempty"`
	SellerName         string                 `json:"sellerName,omitempty"`
	SellerAvatar       string                 `json:"sellerAvatar,omitempty"`
	CreatedAt          string                 `json:"createdAt"`
	UpdatedAt          string                 `json:"updatedAt"`
	PublishedAt        *string                `json:"publishedAt,omitempty"`
}

// CreateProductRequest represents the request body for creating a product
type CreateProductRequest struct {
	Name             string                 `json:"name"`
	Description      string                 `json:"description"`
	ShortDescription string                 `json:"shortDescription"`
	Price            int64                  `json:"price"` // in cents
	CompareAtPrice   int64                  `json:"compareAtPrice"`
	Images           []string               `json:"images"`
	Category         string                 `json:"category"`
	Type             string                 `json:"type"`
	Tags             []string               `json:"tags"`
	UnlimitedStock   bool                   `json:"unlimitedStock"`
	Stock            int                    `json:"stock"`
	Metadata         map[string]interface{} `json:"metadata"`
}

// GetProducts returns a list of products with filtering
// GET /api/products?category=course&limit=100&status=active
func (h *ProductsHandler) GetProducts(c *fiber.Ctx) error {
	// Parse query params
	category := c.Query("category", "")
	status := c.Query("status", "active")
	limitStr := c.Query("limit", "100")
	offsetStr := c.Query("offset", "0")

	limit, _ := strconv.Atoi(limitStr)
	offset, _ := strconv.Atoi(offsetStr)

	// Build SQL query
	query := `
		SELECT 
			p.id, p.seller_id, p.name, p.slug, p.description, p.short_description,
			p.price, p.compare_at_price, p.discount_percentage,
			p.images, p.thumbnail_url, p.category, p.type, p.tags,
			p.stock, p.unlimited_stock,
			p.views_count, p.sales_count, p.rating, p.reviews_count, p.favorites_count,
			p.status, p.metadata,
			p.created_at, p.updated_at, p.published_at,
			COALESCE(u.name, u.username, '') as seller_name,
			COALESCE(u.avatar_url, '') as seller_avatar
		FROM marketplace_products p
		LEFT JOIN users u ON p.seller_id = u.id
		WHERE p.status = $1
	`

	args := []interface{}{status}
	argPos := 2

	if category != "" {
		query += fmt.Sprintf(" AND p.category = $%d", argPos)
		args = append(args, category)
		argPos++
	}

	// Order by created_at DESC
	query += " ORDER BY p.created_at DESC"

	// Add pagination
	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", argPos, argPos+1)
	args = append(args, limit, offset)

	log.Printf("[GetProducts] Query: %s, Args: %v", query, args)

	rows, err := h.db.Query(query, args...)
	if err != nil {
		log.Printf("[GetProducts] Database error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch products",
		})
	}
	defer rows.Close()

	products := []Product{}
	for rows.Next() {
		var p Product
		var imagesArr pq.StringArray
		var tagsArr pq.StringArray
		var metadataJSON []byte

		err := rows.Scan(
			&p.ID, &p.SellerID, &p.Name, &p.Slug, &p.Description, &p.ShortDescription,
			&p.Price, &p.CompareAtPrice, &p.DiscountPercentage,
			&imagesArr, &p.ThumbnailURL, &p.Category, &p.Type, &tagsArr,
			&p.Stock, &p.UnlimitedStock,
			&p.ViewsCount, &p.SalesCount, &p.Rating, &p.ReviewsCount, &p.FavoritesCount,
			&p.Status, &metadataJSON,
			&p.CreatedAt, &p.UpdatedAt, &p.PublishedAt,
			&p.SellerName, &p.SellerAvatar,
		)
		if err != nil {
			log.Printf("[GetProducts] Scan error: %v", err)
			continue
		}

		p.Images = imagesArr
		p.Tags = tagsArr

		// Parse metadata JSONB
		if len(metadataJSON) > 0 {
			json.Unmarshal(metadataJSON, &p.Metadata)
		}

		products = append(products, p)
	}

	// Get total count
	countQuery := `SELECT COUNT(*) FROM marketplace_products WHERE status = $1`
	countArgs := []interface{}{status}
	if category != "" {
		countQuery += " AND category = $2"
		countArgs = append(countArgs, category)
	}

	var total int
	err = h.db.QueryRow(countQuery, countArgs...).Scan(&total)
	if err != nil {
		log.Printf("[GetProducts] Count error: %v", err)
		total = len(products)
	}

	log.Printf("[GetProducts] Found %d products (total: %d)", len(products), total)

	return c.JSON(fiber.Map{
		"products": products,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
	})
}

// GetProduct returns a single product by ID
// GET /api/products/:id
func (h *ProductsHandler) GetProduct(c *fiber.Ctx) error {
	productID := c.Params("id")

	query := `
		SELECT 
			p.id, p.seller_id, p.name, p.slug, p.description, p.short_description,
			p.price, p.compare_at_price, p.discount_percentage,
			p.images, p.thumbnail_url, p.category, p.type, p.tags,
			p.stock, p.unlimited_stock,
			p.views_count, p.sales_count, p.rating, p.reviews_count, p.favorites_count,
			p.status, p.metadata,
			p.created_at, p.updated_at, p.published_at,
			COALESCE(u.name, u.username, '') as seller_name,
			COALESCE(u.avatar_url, '') as seller_avatar
		FROM marketplace_products p
		LEFT JOIN users u ON p.seller_id = u.id
		WHERE p.id = $1
	`

	var p Product
	var imagesArr pq.StringArray
	var tagsArr pq.StringArray
	var metadataJSON []byte

	err := h.db.QueryRow(query, productID).Scan(
		&p.ID, &p.SellerID, &p.Name, &p.Slug, &p.Description, &p.ShortDescription,
		&p.Price, &p.CompareAtPrice, &p.DiscountPercentage,
		&imagesArr, &p.ThumbnailURL, &p.Category, &p.Type, &tagsArr,
		&p.Stock, &p.UnlimitedStock,
		&p.ViewsCount, &p.SalesCount, &p.Rating, &p.ReviewsCount, &p.FavoritesCount,
		&p.Status, &metadataJSON,
		&p.CreatedAt, &p.UpdatedAt, &p.PublishedAt,
		&p.SellerName, &p.SellerAvatar,
	)

	if err == sql.ErrNoRows {
		return c.Status(404).JSON(fiber.Map{
			"error": "Product not found",
		})
	}
	if err != nil {
		log.Printf("[GetProduct] Database error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch product",
		})
	}

	p.Images = imagesArr
	p.Tags = tagsArr

	// Parse metadata JSONB
	if len(metadataJSON) > 0 {
		json.Unmarshal(metadataJSON, &p.Metadata)
	}

	return c.JSON(p)
}

// CreateProduct creates a new marketplace product
// POST /api/products
func (h *ProductsHandler) CreateProduct(c *fiber.Ctx) error {
	// Get user ID from JWT token (set by auth middleware)
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userIDStr, ok := userID.(string)
	if !ok {
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// Parse request body
	var req CreateProductRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("[CreateProduct] Parse error: %v", err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Validate required fields
	if req.Name == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product name is required",
		})
	}
	if req.Price < 0 {
		return c.Status(400).JSON(fiber.Map{
			"error": "Price must be non-negative",
		})
	}
	if req.Category == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Category is required",
		})
	}

	// Validate category
	validCategories := []string{"course", "bot", "consultant", "signal", "indicator", "strategy"}
	isValidCategory := false
	for _, cat := range validCategories {
		if req.Category == cat {
			isValidCategory = true
			break
		}
	}
	if !isValidCategory {
		return c.Status(400).JSON(fiber.Map{
			"error": fmt.Sprintf("Invalid category. Must be one of: %s", strings.Join(validCategories, ", ")),
		})
	}

	// Check seller verification status
	var verificationStatus string
	err := h.db.QueryRow(`
		SELECT status FROM seller_verifications 
		WHERE user_id = $1 
		ORDER BY created_at DESC 
		LIMIT 1
	`, userIDStr).Scan(&verificationStatus)

	if err != nil || verificationStatus != "approved" {
		return c.Status(403).JSON(fiber.Map{
			"error": "Seller verification required. Please complete KYC verification.",
		})
	}

	// Generate slug from name
	var slug string
	err = h.db.QueryRow("SELECT generate_product_slug($1)", req.Name).Scan(&slug)
	if err != nil {
		log.Printf("[CreateProduct] Slug generation error: %v", err)
		// Fallback: simple slug generation
		slug = strings.ToLower(strings.ReplaceAll(req.Name, " ", "-"))
	}

	// Calculate discount percentage
	discountPercentage := 0
	if req.CompareAtPrice > 0 && req.Price < req.CompareAtPrice {
		discountPercentage = int(((req.CompareAtPrice - req.Price) * 100) / req.CompareAtPrice)
	}

	// Set default type if not provided
	if req.Type == "" {
		req.Type = "digital"
	}

	// Convert metadata to JSONB
	metadataJSON, err := json.Marshal(req.Metadata)
	if err != nil {
		log.Printf("[CreateProduct] Metadata marshal error: %v", err)
		metadataJSON = []byte("{}")
	}

	// Get first image as thumbnail
	thumbnailURL := ""
	if len(req.Images) > 0 {
		thumbnailURL = req.Images[0]
	}

	// Insert product into database
	productID := uuid.New().String()
	now := time.Now()

	query := `
		INSERT INTO marketplace_products (
			id, seller_id, name, slug, description, short_description,
			price, compare_at_price, discount_percentage,
			images, thumbnail_url, category, type, tags,
			stock, unlimited_stock,
			status, metadata,
			created_at, updated_at, published_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9,
			$10, $11, $12, $13, $14,
			$15, $16,
			$17, $18,
			$19, $20, $21
		)
		RETURNING id, created_at, updated_at
	`

	var createdAt, updatedAt time.Time
	err = h.db.QueryRow(
		query,
		productID, userIDStr, req.Name, slug, req.Description, req.ShortDescription,
		req.Price, req.CompareAtPrice, discountPercentage,
		pq.Array(req.Images), thumbnailURL, req.Category, req.Type, pq.Array(req.Tags),
		req.Stock, req.UnlimitedStock,
		"active", metadataJSON,
		now, now, now,
	).Scan(&productID, &createdAt, &updatedAt)

	if err != nil {
		log.Printf("[CreateProduct] Insert error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create product",
		})
	}

	// Fetch the created product with seller info
	var product Product
	var imagesArr pq.StringArray
	var tagsArr pq.StringArray
	var metadataResp []byte
	var publishedAt *time.Time

	selectQuery := `
		SELECT 
			p.id, p.seller_id, p.name, p.slug, p.description, p.short_description,
			p.price, p.compare_at_price, p.discount_percentage,
			p.images, p.thumbnail_url, p.category, p.type, p.tags,
			p.stock, p.unlimited_stock,
			p.views_count, p.sales_count, p.rating, p.reviews_count, p.favorites_count,
			p.status, p.metadata,
			p.created_at, p.updated_at, p.published_at,
			COALESCE(u.name, u.username, '') as seller_name,
			COALESCE(u.avatar_url, '') as seller_avatar
		FROM marketplace_products p
		LEFT JOIN users u ON p.seller_id = u.id
		WHERE p.id = $1
	`

	err = h.db.QueryRow(selectQuery, productID).Scan(
		&product.ID, &product.SellerID, &product.Name, &product.Slug, 
		&product.Description, &product.ShortDescription,
		&product.Price, &product.CompareAtPrice, &product.DiscountPercentage,
		&imagesArr, &product.ThumbnailURL, &product.Category, &product.Type, &tagsArr,
		&product.Stock, &product.UnlimitedStock,
		&product.ViewsCount, &product.SalesCount, &product.Rating, 
		&product.ReviewsCount, &product.FavoritesCount,
		&product.Status, &metadataResp,
		&createdAt, &updatedAt, &publishedAt,
		&product.SellerName, &product.SellerAvatar,
	)

	if err != nil {
		log.Printf("[CreateProduct] Select error: %v", err)
		// Return basic product info even if select fails
		return c.Status(201).JSON(fiber.Map{
			"id":        productID,
			"name":      req.Name,
			"slug":      slug,
			"createdAt": createdAt.Format(time.RFC3339),
		})
	}

	product.Images = imagesArr
	product.Tags = tagsArr
	product.CreatedAt = createdAt.Format(time.RFC3339)
	product.UpdatedAt = updatedAt.Format(time.RFC3339)
	if publishedAt != nil {
		publishedAtStr := publishedAt.Format(time.RFC3339)
		product.PublishedAt = &publishedAtStr
	}

	// Parse metadata
	if len(metadataResp) > 0 {
		json.Unmarshal(metadataResp, &product.Metadata)
	}

	log.Printf("[CreateProduct] Success! Product ID: %s, Name: %s, Category: %s", productID, req.Name, req.Category)

	return c.Status(201).JSON(product)
}
