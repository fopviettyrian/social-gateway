package email

import (
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPClient handles email sending via SMTP (for local development with Mailpit)
type SMTPClient struct {
	Host     string
	Port     string
	FromMail string
	FromName string
}

// NewSMTPClient creates a new SMTP email client
func NewSMTPClient(host, port, fromEmail, fromName string) *SMTPClient {
	if fromName == "" {
		fromName = "X-18 Social"
	}
	if host == "" {
		host = "localhost"
	}
	if port == "" {
		port = "1025"
	}
	return &SMTPClient{
		Host:     host,
		Port:     port,
		FromMail: fromEmail,
		FromName: fromName,
	}
}

// SendEmail sends an email via SMTP with timeout
func (s *SMTPClient) SendEmail(to, subject, html, text string) error {
	// If text is empty, use a plain text version of the email
	if text == "" {
		text = "Please view this email in an HTML-compatible client."
	}

	// Build email message (RFC 5322)
	from := fmt.Sprintf("%s <%s>", s.FromName, s.FromMail)
	
	// Build MIME message with HTML and plain text
	message := []string{
		fmt.Sprintf("From: %s", from),
		fmt.Sprintf("To: %s", to),
		fmt.Sprintf("Subject: %s", subject),
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=boundary123",
		"",
		"--boundary123",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		text,
		"",
		"--boundary123",
		"Content-Type: text/html; charset=UTF-8",
		"",
		html,
		"",
		"--boundary123--",
	}

	msg := []byte(strings.Join(message, "\r\n"))

	// Connect to SMTP server with timeout
	addr := fmt.Sprintf("%s:%s", s.Host, s.Port)
	
	// Dial with 10 second timeout
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return fmt.Errorf("failed to connect to SMTP server: %w", err)
	}
	defer conn.Close()

	// Set deadline for all operations on this connection (10 seconds)
	conn.SetDeadline(time.Now().Add(10 * time.Second))

	// Create SMTP client from connection
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return fmt.Errorf("failed to create SMTP client: %w", err)
	}
	defer client.Close()

	// Set sender
	if err := client.Mail(s.FromMail); err != nil {
		return fmt.Errorf("failed to set sender: %w", err)
	}

	// Set recipient
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("failed to set recipient: %w", err)
	}

	// Send message data
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("failed to open data writer: %w", err)
	}
	defer wc.Close()

	if _, err := wc.Write(msg); err != nil {
		return fmt.Errorf("failed to write message: %w", err)
	}

	return nil
}

// SendVerificationEmail sends email verification code
func (s *SMTPClient) SendVerificationEmail(to, code string) error {
	subject := "Verify your X-18 Social account"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Verify Your Email Address</h2>
        <p>Your verification code is:</p>
        <div style="background: #f4f4f4; padding: 15px; text-align: center; font-size: 32px; font-weight: bold; letter-spacing: 5px; margin: 20px 0;">
            %s
        </div>
        <p>This code will expire in 15 minutes.</p>
        <p>If you didn't request this code, please ignore this email.</p>
    </div>
</body>
</html>
`, code)
	
	text := fmt.Sprintf("Your verification code is: %s\n\nThis code will expire in 15 minutes.", code)
	return s.SendEmail(to, subject, html, text)
}

// SendPasswordResetEmail sends password reset code
func (s *SMTPClient) SendPasswordResetEmail(to, code string) error {
	subject := "Reset your X-18 Social password"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Password Reset Request</h2>
        <p>Your password reset code is:</p>
        <div style="background: #f4f4f4; padding: 15px; text-align: center; font-size: 32px; font-weight: bold; letter-spacing: 5px; margin: 20px 0;">
            %s
        </div>
        <p>This code will expire in 60 minutes.</p>
        <p>If you didn't request a password reset, please ignore this email.</p>
    </div>
</body>
</html>
`, code)
	
	text := fmt.Sprintf("Your password reset code is: %s\n\nThis code will expire in 60 minutes.", code)
	return s.SendEmail(to, subject, html, text)
}

// Send2FAEmail sends 2FA verification code
func (s *SMTPClient) Send2FAEmail(to, code string) error {
	subject := "Your X-18 Social 2FA Code"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Two-Factor Authentication</h2>
        <p>Your 2FA code is:</p>
        <div style="background: #f4f4f4; padding: 15px; text-align: center; font-size: 32px; font-weight: bold; letter-spacing: 5px; margin: 20px 0;">
            %s
        </div>
        <p>This code will expire in 5 minutes.</p>
        <p>If you didn't request this code, your account may be compromised. Please secure your account immediately.</p>
    </div>
</body>
</html>
`, code)
	
	text := fmt.Sprintf("Your 2FA code is: %s\n\nThis code will expire in 5 minutes.", code)
	return s.SendEmail(to, subject, html, text)
}

// SendEmailChangeVerificationEmail sends verification code to NEW email address
func (s *SMTPClient) SendEmailChangeVerificationEmail(to, code string) error {
	subject := "Xác nhận email mới - X-18 Social"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Xác nhận Email Mới</h2>
        <p>Bạn đã yêu cầu đổi email trên X-18 Social.</p>
        <p>Mã xác nhận của bạn là:</p>
        <div style="background: #f4f4f4; padding: 15px; text-align: center; font-size: 32px; font-weight: bold; letter-spacing: 5px; margin: 20px 0;">
            %s
        </div>
        <p><strong>Mã này sẽ hết hạn sau 15 phút.</strong></p>
        <p>Nếu bạn không yêu cầu đổi email, vui lòng bỏ qua email này.</p>
        <hr style="margin: 30px 0; border: none; border-top: 1px solid #eee;">
        <p style="font-size: 12px; color: #999;">X-18 Social - Social Network Platform</p>
    </div>
</body>
</html>
`, code)
	
	text := fmt.Sprintf(`Xác nhận Email Mới - X-18 Social

Bạn đã yêu cầu đổi email trên X-18 Social.

Mã xác nhận của bạn là: %s

Mã này sẽ hết hạn sau 15 phút.

Nếu bạn không yêu cầu đổi email, vui lòng bỏ qua email này.`, code)
	
	return s.SendEmail(to, subject, html, text)
}

// SendEmailChangeNotificationEmail sends notification to OLD email address
func (s *SMTPClient) SendEmailChangeNotificationEmail(to, oldEmail, newEmail string) error {
	subject := "Thông báo đổi email - X-18 Social"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2 style="color: #ff6b6b;">⚠️ Thông Báo Đổi Email</h2>
        <p>Có yêu cầu đổi email cho tài khoản của bạn trên X-18 Social:</p>
        <div style="background: #fff3cd; border-left: 4px solid #ffc107; padding: 15px; margin: 20px 0;">
            <p style="margin: 5px 0;"><strong>Email cũ:</strong> %s</p>
            <p style="margin: 5px 0;"><strong>Email mới:</strong> %s</p>
        </div>
        <p><strong style="color: #ff6b6b;">Nếu đây KHÔNG PHẢI là bạn:</strong></p>
        <ul>
            <li>Tài khoản của bạn có thể đã bị xâm nhập</li>
            <li>Vui lòng đổi mật khẩu ngay lập tức</li>
            <li>Kiểm tra và bật xác thực 2 lớp (2FA/TOTP)</li>
            <li>Liên hệ support nếu cần hỗ trợ</li>
        </ul>
        <p>Nếu đây là bạn, email mới sẽ cần được xác nhận trước khi thay đổi có hiệu lực.</p>
        <hr style="margin: 30px 0; border: none; border-top: 1px solid #eee;">
        <p style="font-size: 12px; color: #999;">X-18 Social - Social Network Platform</p>
    </div>
</body>
</html>
`, oldEmail, newEmail)
	
	text := fmt.Sprintf(`⚠️ Thông Báo Đổi Email - X-18 Social

Có yêu cầu đổi email cho tài khoản của bạn trên X-18 Social:

Email cũ: %s
Email mới: %s

Nếu đây KHÔNG PHẢI là bạn:
- Tài khoản của bạn có thể đã bị xâm nhập
- Vui lòng đổi mật khẩu ngay lập tức
- Kiểm tra và bật xác thực 2 lớp (2FA/TOTP)
- Liên hệ support nếu cần hỗ trợ

Nếu đây là bạn, email mới sẽ cần được xác nhận trước khi thay đổi có hiệu lực.`, oldEmail, newEmail)
	
	return s.SendEmail(to, subject, html, text)
}

// SendPasswordResetLink sends password reset link with token (NEW: link-based flow)
func (s *SMTPClient) SendPasswordResetLink(to, resetLink string) error {
	subject := "Reset your X-18 Social password"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Password Reset Request</h2>
        <p>We received a request to reset your password for your X-18 Social account.</p>
        <p>Click the button below to reset your password:</p>
        <div style="text-align: center; margin: 30px 0;">
            <a href="%s" style="background: #4CAF50; color: white; padding: 15px 30px; text-decoration: none; border-radius: 5px; font-weight: bold; display: inline-block;">Reset Password</a>
        </div>
        <p>Or copy and paste this link into your browser:</p>
        <div style="background: #f4f4f4; padding: 10px; word-break: break-all; font-size: 12px; margin: 20px 0;">
            %s
        </div>
        <p><strong>This link will expire in 30 minutes.</strong></p>
        <p>If you didn't request a password reset, please ignore this email. Your password will not be changed.</p>
        <hr style="margin: 30px 0; border: none; border-top: 1px solid #eee;">
        <p style="font-size: 12px; color: #999;">X-18 Social - Social Network Platform</p>
    </div>
</body>
</html>
`, resetLink, resetLink)
	
	text := fmt.Sprintf(`Reset Your Password - X-18 Social

We received a request to reset your password for your X-18 Social account.

Click this link to reset your password:
%s

This link will expire in 30 minutes.

If you didn't request a password reset, please ignore this email. Your password will not be changed.`, resetLink)
	
	return s.SendEmail(to, subject, html, text)
}

// SendPasswordChangedNotification sends notification after successful password change
func (s *SMTPClient) SendPasswordChangedNotification(to string) error {
	subject := "Your X-18 Social password was changed"
	html := `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2 style="color: #4CAF50;">✓ Password Changed Successfully</h2>
        <p>Your X-18 Social password was successfully changed.</p>
        <div style="background: #e8f5e9; border-left: 4px solid #4CAF50; padding: 15px; margin: 20px 0;">
            <p style="margin: 5px 0;"><strong>What happened:</strong></p>
            <ul style="margin: 10px 0;">
                <li>Your password was updated</li>
                <li>All active sessions were logged out for security</li>
                <li>You'll need to log in again with your new password</li>
            </ul>
        </div>
        <p><strong style="color: #ff6b6b;">If you did NOT make this change:</strong></p>
        <ul>
            <li>Your account may have been compromised</li>
            <li>Contact support immediately</li>
            <li>Enable 2FA/TOTP for additional security</li>
        </ul>
        <hr style="margin: 30px 0; border: none; border-top: 1px solid #eee;">
        <p style="font-size: 12px; color: #999;">X-18 Social - Social Network Platform</p>
    </div>
</body>
</html>
`
	
	text := `Password Changed Successfully - X-18 Social

Your X-18 Social password was successfully changed.

What happened:
- Your password was updated
- All active sessions were logged out for security
- You'll need to log in again with your new password

If you did NOT make this change:
- Your account may have been compromised
- Contact support immediately
- Enable 2FA/TOTP for additional security`
	
	return s.SendEmail(to, subject, html, text)
}
