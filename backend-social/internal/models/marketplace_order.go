package models

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// OrderStatus represents the order fulfillment status
type OrderStatus string

const (
	OrderStatusPending    OrderStatus = "pending"
	OrderStatusProcessing OrderStatus = "processing"
	OrderStatusShipped    OrderStatus = "shipped"
	OrderStatusDelivered  OrderStatus = "delivered"
	OrderStatusCancelled  OrderStatus = "cancelled"
	OrderStatusRefunded   OrderStatus = "refunded"
)

// PaymentStatus represents the payment processing status
type PaymentStatus string

const (
	PaymentStatusPending  PaymentStatus = "pending"
	PaymentStatusPaid     PaymentStatus = "paid"
	PaymentStatusFailed   PaymentStatus = "failed"
	PaymentStatusRefunded PaymentStatus = "refunded"
)

// ShippingAddress represents a shipping address
type ShippingAddress struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Address   string `json:"address"`
	Apartment string `json:"apartment"`
	City      string `json:"city"`
	State     string `json:"state"`
	ZipCode   string `json:"zipCode"`
	Country   string `json:"country"`
}

// Scan implements sql.Scanner for ShippingAddress
func (a *ShippingAddress) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	bytes, ok := value.([]byte)
	if !ok {
		return nil
	}
	return json.Unmarshal(bytes, a)
}

// Value implements driver.Valuer for ShippingAddress
func (a ShippingAddress) Value() (driver.Value, error) {
	return json.Marshal(a)
}

// ShippingMethod represents a shipping method
type ShippingMethod struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Price         float64 `json:"price"`
	EstimatedDays string  `json:"estimatedDays"`
	Description   string  `json:"description"`
}

// Scan implements sql.Scanner for ShippingMethod
func (m *ShippingMethod) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	bytes, ok := value.([]byte)
	if !ok {
		return nil
	}
	return json.Unmarshal(bytes, m)
}

// Value implements driver.Valuer for ShippingMethod
func (m ShippingMethod) Value() (driver.Value, error) {
	return json.Marshal(m)
}

// MarketplaceOrder represents a marketplace order
type MarketplaceOrder struct {
	ID          uuid.UUID `json:"id" db:"id"`
	UserID      uuid.UUID `json:"userId" db:"user_id"`
	OrderNumber string    `json:"orderNumber" db:"order_number"`

	// Pricing (in cents)
	Subtotal     int64 `json:"subtotal" db:"subtotal"`
	ShippingCost int64 `json:"shippingCost" db:"shipping_cost"`
	Tax          int64 `json:"tax" db:"tax"`
	Total        int64 `json:"total" db:"total"`

	// Shipping info
	ShippingAddress ShippingAddress `json:"shippingAddress" db:"shipping_address"`
	ShippingMethod  ShippingMethod  `json:"shippingMethod" db:"shipping_method"`
	TrackingNumber  *string         `json:"trackingNumber,omitempty" db:"tracking_number"`

	// Status
	OrderStatus   OrderStatus   `json:"orderStatus" db:"order_status"`
	PaymentStatus PaymentStatus `json:"paymentStatus" db:"payment_status"`

	// Stripe integration
	StripePaymentIntentID *string `json:"stripePaymentIntentId,omitempty" db:"stripe_payment_intent_id"`
	StripeChargeID        *string `json:"stripeChargeId,omitempty" db:"stripe_charge_id"`

	// Notes
	CustomerNotes *string `json:"customerNotes,omitempty" db:"customer_notes"`
	AdminNotes    *string `json:"adminNotes,omitempty" db:"admin_notes"`

	// Timestamps
	CreatedAt   time.Time  `json:"createdAt" db:"created_at"`
	UpdatedAt   time.Time  `json:"updatedAt" db:"updated_at"`
	PaidAt      *time.Time `json:"paidAt,omitempty" db:"paid_at"`
	ShippedAt   *time.Time `json:"shippedAt,omitempty" db:"shipped_at"`
	DeliveredAt *time.Time `json:"deliveredAt,omitempty" db:"delivered_at"`
	CancelledAt *time.Time `json:"cancelledAt,omitempty" db:"cancelled_at"`

	// Related items (not in DB, loaded separately with proper foreign key)
	Items      []MarketplaceOrderItem `gorm:"foreignKey:OrderID;references:ID" json:"items,omitempty"`
	ItemsCount int                    `gorm:"-" json:"itemsCount"`
}

// MarketplaceOrderItem represents an item in a marketplace order
type MarketplaceOrderItem struct {
	ID      uuid.UUID `json:"id" db:"id"`
	OrderID uuid.UUID `json:"orderId" db:"order_id"`

	// Product info (snapshot at time of purchase)
	ProductID    string `json:"productId" db:"product_id"`
	ProductName  string `json:"productName" db:"product_name"`
	ProductImage string `json:"productImage" db:"product_image"`

	// Purchase details
	Quantity int   `json:"quantity" db:"quantity"`
	Price    int64 `json:"price" db:"price"`       // Price per unit in cents
	Subtotal int64 `json:"subtotal" db:"subtotal"` // price * quantity

	// Selected options
	SelectedColor *string `json:"selectedColor,omitempty" db:"selected_color"`
	SelectedSize  *string `json:"selectedSize,omitempty" db:"selected_size"`

	CreatedAt time.Time `json:"createdAt" db:"created_at"`
}

// CreateMarketplaceOrderRequest represents the request to create an order
type CreateMarketplaceOrderRequest struct {
	Items []struct {
		ProductID     string  `json:"productId" binding:"required"`
		Quantity      int     `json:"quantity" binding:"required,min=1"`
		Price         float64 `json:"price" binding:"required,min=0"`
		SelectedColor *string `json:"selectedColor,omitempty"`
		SelectedSize  *string `json:"selectedSize,omitempty"`
	} `json:"items" binding:"required,min=1"`
	ShippingAddress  ShippingAddress `json:"shippingAddress" binding:"required"`
	ShippingMethodID string          `json:"shippingMethodId" binding:"required"`
	CustomerNotes    *string         `json:"customerNotes,omitempty"`
}

// CreateMarketplaceOrderResponse represents the response after creating an order
type CreateMarketplaceOrderResponse struct {
	Order        *MarketplaceOrder `json:"order"`
	ClientSecret string            `json:"clientSecret"` // Stripe Payment Intent client secret
}

// MarketplaceOrderFilters represents filters for querying orders
type MarketplaceOrderFilters struct {
	Status        *OrderStatus   `json:"status,omitempty"`
	PaymentStatus *PaymentStatus `json:"paymentStatus,omitempty"`
	DateFrom      *time.Time     `json:"dateFrom,omitempty"`
	DateTo        *time.Time     `json:"dateTo,omitempty"`
	Limit         int            `json:"limit,omitempty"`
	Offset        int            `json:"offset,omitempty"`
}

// MarketplaceOrderStats represents order statistics for a user
type MarketplaceOrderStats struct {
	TotalOrders     int   `json:"totalOrders"`
	TotalSpent      int64 `json:"totalSpent"` // in cents
	PendingOrders   int   `json:"pendingOrders"`
	CompletedOrders int   `json:"completedOrders"`
}

// CentsToFloat converts cents to float dollar amount
func CentsToFloat(cents int64) float64 {
	return float64(cents) / 100.0
}

// FloatToCents converts float dollar amount to cents
func FloatToCents(amount float64) int64 {
	return int64(amount * 100)
}
