package email

// EmailClient defines the interface for email sending services
type EmailClient interface {
	SendEmail(to, subject, html, text string) error
	SendVerificationEmail(to, code string) error
	SendPasswordResetEmail(to, code string) error // DEPRECATED: Use SendPasswordResetLink for token-based flow
	SendPasswordResetLink(to, resetLink string) error // NEW: Token-based password reset
	SendPasswordChangedNotification(to string) error  // NEW: Notify user of password change
	Send2FAEmail(to, code string) error
	SendEmailChangeVerificationEmail(to, code string) error
	SendEmailChangeNotificationEmail(to, oldEmail, newEmail string) error
}

// Ensure implementations satisfy the interface
var (
	_ EmailClient = (*ResendClient)(nil)
	_ EmailClient = (*SESClient)(nil)
	_ EmailClient = (*SMTPClient)(nil)
)
