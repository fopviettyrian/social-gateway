package email

import (
	"fmt"
	"strings"
)

// SendPurchaseReceipt sends purchase receipt email using React Email template
func (c *ResendClient) SendPurchaseReceipt(to, orderID, customerEmail, billingName, cardLast4 string, total float64) error {
	subject := fmt.Sprintf("Your Purchase Receipt - Order #%s", orderID)

	// Load HTML template
	htmlTemplate, err := loadEmailTemplate("purchase-receipt.html")
	if err != nil {
		// Fallback to simple HTML if template not found
		htmlTemplate = generateSimplePurchaseReceipt(orderID, total)
	}

	// Replace placeholders
	html := strings.ReplaceAll(htmlTemplate, "{{customer_email}}", customerEmail)
	html = strings.ReplaceAll(html, "{{order_id}}", orderID)
	html = strings.ReplaceAll(html, "{{billing_name}}", billingName)
	html = strings.ReplaceAll(html, "{{card_last4}}", cardLast4)
	html = strings.ReplaceAll(html, "{{total}}", fmt.Sprintf("%.2f", total))

	text := fmt.Sprintf(`
TYRIAN TRADE - Purchase Receipt

Order ID: %s
Total: $%.2f

Thank you for your purchase!

View your products: https://app.x18.pro/marketplace

© 2025 Tyrian Trade. All rights reserved.
`, orderID, total)

	return c.SendEmail(to, subject, html, text)
}

// SendSubscriptionConfirmation sends subscription confirmation using React Email template
func (c *ResendClient) SendSubscriptionConfirmation(to, subscriptionID, creatorName, subscriptionType string, price float64) error {
	subject := "Subscription Confirmed - Tyrian Trade"

	htmlTemplate, err := loadEmailTemplate("subscription-confirmation.html")
	if err != nil {
		htmlTemplate = generateSimpleSubscriptionConfirmation(creatorName, subscriptionType, price)
	}

	html := strings.ReplaceAll(htmlTemplate, "{{subscription_id}}", subscriptionID)
	html = strings.ReplaceAll(html, "{{creator_name}}", creatorName)
	html = strings.ReplaceAll(html, "{{subscription_type}}", subscriptionType)
	html = strings.ReplaceAll(html, "{{price}}", fmt.Sprintf("%.2f", price))

	text := fmt.Sprintf(`
TYRIAN TRADE - Subscription Confirmed

You're now subscribed to %s's %s

Monthly: $%.2f

Manage subscription: https://app.x18.pro/settings?tab=billing

© 2025 Tyrian Trade. All rights reserved.
`, creatorName, subscriptionType, price)

	return c.SendEmail(to, subject, html, text)
}
