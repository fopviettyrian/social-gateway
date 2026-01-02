package email

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// loadEmailTemplate loads HTML template from file
func loadEmailTemplate(filename string) (string, error) {
	// Use absolute path for Docker container
	templatePath := filepath.Join("/app", "templates", "emails", "html", filename)

	log.Printf("[EMAIL_TEMPLATE] 🔍 Attempting to load template: %s", filename)
	log.Printf("[EMAIL_TEMPLATE] 📂 Full path: %s", templatePath)

	// Check if file exists before reading
	if _, err := os.Stat(templatePath); os.IsNotExist(err) {
		log.Printf("[EMAIL_TEMPLATE] ❌ Template file not found: %s", templatePath)
		return "", fmt.Errorf("template file not found: %s", templatePath)
	}

	data, err := os.ReadFile(templatePath)
	if err != nil {
		log.Printf("[EMAIL_TEMPLATE] ❌ Failed to read template %s: %v", filename, err)
		return "", fmt.Errorf("failed to load template %s: %w", filename, err)
	}

	log.Printf("[EMAIL_TEMPLATE] ✅ Template loaded successfully: %s (%d bytes)", filename, len(data))
	return string(data), nil
}

// generateSimplePurchaseReceipt creates a fallback HTML template for purchase receipts
func generateSimplePurchaseReceipt(orderID string, total float64) string {
	return fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"></head>
<body style="background:#0a0a0a;color:#fff;font-family:sans-serif;padding:40px;">
<div style="max-width:600px;margin:0 auto;background:#181a20;border:1px solid #2a2d35;border-radius:16px;padding:40px;">
<h1 style="color:#A06AFF;margin:0 0 20px 0;">Purchase Receipt</h1>
<p style="color:#E0E0E0;">Order ID: <strong>%s</strong></p>
<p style="color:#E0E0E0;">Total: <strong style="color:#2EBD85;">$%.2f</strong></p>
<p style="color:#888;margin-top:30px;">Thank you for your purchase on Tyrian Trade!</p>
<a href="https://app.x18.pro/marketplace" style="display:inline-block;background:linear-gradient(to right,#A06AFF,#7C3AED);color:#fff;padding:12px 24px;border-radius:999px;text-decoration:none;margin-top:20px;">View Marketplace</a>
</div>
</body>
</html>
`, orderID, total)
}

// generateSimpleSubscriptionConfirmation creates a fallback HTML template for subscription confirmations
func generateSimpleSubscriptionConfirmation(creatorName, subscriptionType string, price float64) string {
	return fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"></head>
<body style="background:#0a0a0a;color:#fff;font-family:sans-serif;padding:40px;">
<div style="max-width:600px;margin:0 auto;background:#181a20;border:1px solid #2a2d35;border-radius:16px;padding:40px;">
<h1 style="color:#2EBD85;margin:0 0 20px 0;">✓ Subscription Active!</h1>
<p style="color:#E0E0E0;">You're now subscribed to <strong>%s</strong>'s %s</p>
<p style="color:#E0E0E0;">Monthly: <strong style="color:#A06AFF;">$%.2f</strong></p>
<p style="color:#888;margin-top:30px;">Access your subscription content now!</p>
<a href="https://app.x18.pro/settings?tab=billing" style="display:inline-block;background:#A06AFF;color:#fff;padding:12px 24px;border-radius:999px;text-decoration:none;margin-top:20px;">Manage Subscription</a>
</div>
</body>
</html>
`, creatorName, subscriptionType, price)
}
