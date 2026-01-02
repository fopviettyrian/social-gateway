package email

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// SESClient handles email sending via AWS SES
type SESClient struct {
	client    *sesv2.Client
	FromEmail string
	FromName  string
}

// NewSESClient creates a new AWS SES email client
func NewSESClient(region, fromEmail, fromName string) (*SESClient, error) {
	if fromName == "" {
		fromName = "Tyrian Trade"
	}

	// Load AWS configuration
	cfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithRegion(region),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	// Create SES client
	client := sesv2.NewFromConfig(cfg)

	return &SESClient{
		client:    client,
		FromEmail: fromEmail,
		FromName:  fromName,
	}, nil
}

// SendEmail sends an email via AWS SES
func (c *SESClient) SendEmail(to, subject, html, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Prepare email content
	input := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(fmt.Sprintf("%s <%s>", c.FromName, c.FromEmail)),
		Destination: &types.Destination{
			ToAddresses: []string{to},
		},
		Content: &types.EmailContent{
			Simple: &types.Message{
				Subject: &types.Content{
					Data: aws.String(subject),
				},
				Body: &types.Body{
					Html: &types.Content{
						Data: aws.String(html),
					},
					Text: &types.Content{
						Data: aws.String(text),
					},
				},
			},
		},
	}

	// Send email
	_, err := c.client.SendEmail(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to send email via SES: %w", err)
	}

	return nil
}

// SendVerificationEmail sends email verification code
func (c *SESClient) SendVerificationEmail(to, code string) error {
	subject := "Verify Your Email - Tyrian Trade"

	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Email Verification</title>
</head>
<body style="margin: 0; padding: 0; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif; background-color: #0C1014; color: #E5E7EB;">
    <table width="100%%" cellpadding="0" cellspacing="0" style="background-color: #0C1014; padding: 40px 20px;">
        <tr>
            <td align="center">
                <table width="100%%" cellpadding="0" cellspacing="0" style="max-width: 600px; background-color: #181B22; border-radius: 16px; overflow: hidden; border: 1px solid #2F3336;">
                    <!-- Header -->
                    <tr>
                        <td style="background: linear-gradient(135deg, #A06AFF 0%%, #482090 100%%); padding: 40px 20px; text-align: center;">
                            <h1 style="margin: 0; color: #FFFFFF; font-size: 28px; font-weight: bold;">
                                🔐 Verify Your Email
                            </h1>
                        </td>
                    </tr>
                    
                    <!-- Content -->
                    <tr>
                        <td style="padding: 40px 30px;">
                            <p style="margin: 0 0 20px 0; color: #E5E7EB; font-size: 16px; line-height: 24px;">
                                Welcome to <strong>Tyrian Trade</strong>! To complete your registration, please verify your email address.
                            </p>
                            
                            <p style="margin: 0 0 30px 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                Enter this verification code in the app:
                            </p>
                            
                            <!-- Verification Code -->
                            <table width="100%%" cellpadding="0" cellspacing="0">
                                <tr>
                                    <td align="center" style="padding: 20px 0;">
                                        <div style="background-color: #0C1014; border: 2px solid #A06AFF; border-radius: 12px; padding: 20px; display: inline-block;">
                                            <span style="font-size: 36px; font-weight: bold; letter-spacing: 8px; color: #A06AFF; font-family: 'Courier New', monospace;">
                                                %s
                                            </span>
                                        </div>
                                    </td>
                                </tr>
                            </table>
                            
                            <p style="margin: 30px 0 0 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                This code will expire in <strong style="color: #E5E7EB;">10 minutes</strong>.
                            </p>
                            
                            <p style="margin: 20px 0 0 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                If you didn't request this verification, please ignore this email.
                            </p>
                        </td>
                    </tr>
                    
                    <!-- Footer -->
                    <tr>
                        <td style="background-color: #0C1014; padding: 30px; text-align: center; border-top: 1px solid #2F3336;">
                            <p style="margin: 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                © 2025 Tyrian Trade. All rights reserved.
                            </p>
                            <p style="margin: 10px 0 0 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                This is an automated message, please do not reply.
                            </p>
                        </td>
                    </tr>
                </table>
            </td>
        </tr>
    </table>
</body>
</html>
`, code)

	text := fmt.Sprintf(`
Verify Your Email - Tyrian Trade

Welcome to Tyrian Trade! To complete your registration, please verify your email address.

Your verification code is: %s

This code will expire in 10 minutes.

If you didn't request this verification, please ignore this email.

© 2025 Tyrian Trade. All rights reserved.
`, code)

	return c.SendEmail(to, subject, html, text)
}

// SendPasswordResetLink sends password reset link with token (NEW: link-based flow)
func (c *SESClient) SendPasswordResetLink(to, resetLink string) error {
	subject := "Reset your Tyrian Trade password"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Password Reset Request</h2>
        <p>We received a request to reset your password for your Tyrian Trade account.</p>
        <p>Click the button below to reset your password:</p>
        <div style="text-align: center; margin: 30px 0;">
            <a href="%s" style="background: #4CAF50; color: white; padding: 15px 30px; text-decoration: none; border-radius: 5px; font-weight: bold; display: inline-block;">Reset Password</a>
        </div>
        <p>Or copy and paste this link into your browser:</p>
        <div style="background: #f4f4f4; padding: 10px; word-break: break-all; font-size: 12px; margin: 20px 0;">
            %s
        </div>
        <p><strong>This link will expire in 30 minutes.</strong></p>
        <p>If you didn't request a password reset, please ignore this email.</p>
    </div>
</body>
</html>
`, resetLink, resetLink)
	
	text := fmt.Sprintf(`Reset Your Password - Tyrian Trade

We received a request to reset your password.

Click this link: %s

This link will expire in 30 minutes.

If you didn't request this, please ignore this email.`, resetLink)
	
	return c.SendEmail(to, subject, html, text)
}

// SendPasswordChangedNotification sends notification after password change
func (c *SESClient) SendPasswordChangedNotification(to string) error {
	subject := "Your Tyrian Trade password was changed"
	html := `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2 style="color: #4CAF50;">✓ Password Changed Successfully</h2>
        <p>Your Tyrian Trade password was successfully changed.</p>
        <p><strong>What happened:</strong></p>
        <ul>
            <li>Your password was updated</li>
            <li>All active sessions were logged out for security</li>
            <li>You'll need to log in again with your new password</li>
        </ul>
        <p><strong style="color: #ff6b6b;">If you did NOT make this change:</strong></p>
        <ul>
            <li>Your account may have been compromised</li>
            <li>Contact support immediately</li>
            <li>Enable 2FA for additional security</li>
        </ul>
    </div>
</body>
</html>
`
	
	text := `Password Changed Successfully - Tyrian Trade

Your password was successfully changed.

What happened:
- Your password was updated
- All sessions logged out for security
- Log in with your new password

If you did NOT make this change, contact support immediately.`
	
	return c.SendEmail(to, subject, html, text)
}

// SendEmailChangeVerificationEmail sends verification code to NEW email address
func (c *SESClient) SendEmailChangeVerificationEmail(to, code string) error {
	subject := "Xác nhận email mới - Tyrian Trade"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2>Xác nhận Email Mới</h2>
        <p>Bạn đã yêu cầu đổi email trên Tyrian Trade.</p>
        <p>Mã xác nhận của bạn là:</p>
        <div style="background: #f4f4f4; padding: 15px; text-align: center; font-size: 32px; font-weight: bold; letter-spacing: 5px; margin: 20px 0;">
            %s
        </div>
        <p><strong>Mã này sẽ hết hạn sau 15 phút.</strong></p>
        <p>Nếu bạn không yêu cầu đổi email, vui lòng bỏ qua email này.</p>
        <hr style="margin: 30px 0; border: none; border-top: 1px solid #eee;">
        <p style="font-size: 12px; color: #999;">Tyrian Trade - Social Network Platform</p>
    </div>
</body>
</html>
`, code)
	
	text := fmt.Sprintf(`Xác nhận Email Mới - Tyrian Trade

Bạn đã yêu cầu đổi email trên Tyrian Trade.

Mã xác nhận của bạn là: %s

Mã này sẽ hết hạn sau 15 phút.

Nếu bạn không yêu cầu đổi email, vui lòng bỏ qua email này.`, code)
	
	return c.SendEmail(to, subject, html, text)
}

// SendEmailChangeNotificationEmail sends notification to OLD email address
func (c *SESClient) SendEmailChangeNotificationEmail(to, oldEmail, newEmail string) error {
	subject := "Thông báo đổi email - Tyrian Trade"
	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
</head>
<body style="font-family: Arial, sans-serif; line-height: 1.6; color: #333;">
    <div style="max-width: 600px; margin: 0 auto; padding: 20px;">
        <h2 style="color: #ff6b6b;">⚠️ Thông Báo Đổi Email</h2>
        <p>Có yêu cầu đổi email cho tài khoản của bạn trên Tyrian Trade:</p>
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
        <p style="font-size: 12px; color: #999;">Tyrian Trade - Social Network Platform</p>
    </div>
</body>
</html>
`, oldEmail, newEmail)
	
	text := fmt.Sprintf(`⚠️ Thông Báo Đổi Email - Tyrian Trade

Có yêu cầu đổi email cho tài khoản của bạn trên Tyrian Trade:

Email cũ: %s
Email mới: %s

Nếu đây KHÔNG PHẢI là bạn:
- Tài khoản của bạn có thể đã bị xâm nhập
- Vui lòng đổi mật khẩu ngay lập tức
- Kiểm tra và bật xác thực 2 lớp (2FA/TOTP)
- Liên hệ support nếu cần hỗ trợ

Nếu đây là bạn, email mới sẽ cần được xác nhận trước khi thay đổi có hiệu lực.`, oldEmail, newEmail)
	
	return c.SendEmail(to, subject, html, text)
}

// SendPasswordResetEmail sends password reset code
func (c *SESClient) SendPasswordResetEmail(to, code string) error {
	subject := "Reset Your Password - Tyrian Trade"

	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Password Reset</title>
</head>
<body style="margin: 0; padding: 0; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif; background-color: #0C1014; color: #E5E7EB;">
    <table width="100%%" cellpadding="0" cellspacing="0" style="background-color: #0C1014; padding: 40px 20px;">
        <tr>
            <td align="center">
                <table width="100%%" cellpadding="0" cellspacing="0" style="max-width: 600px; background-color: #181B22; border-radius: 16px; overflow: hidden; border: 1px solid #2F3336;">
                    <!-- Header -->
                    <tr>
                        <td style="background: linear-gradient(135deg, #EF454A 0%%, #C13545 100%%); padding: 40px 20px; text-align: center;">
                            <h1 style="margin: 0; color: #FFFFFF; font-size: 28px; font-weight: bold;">
                                🔑 Password Reset Request
                            </h1>
                        </td>
                    </tr>
                    
                    <!-- Content -->
                    <tr>
                        <td style="padding: 40px 30px;">
                            <p style="margin: 0 0 20px 0; color: #E5E7EB; font-size: 16px; line-height: 24px;">
                                We received a request to reset your password for your <strong>Tyrian Trade</strong> account.
                            </p>
                            
                            <p style="margin: 0 0 30px 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                Use this code to reset your password:
                            </p>
                            
                            <!-- Reset Code -->
                            <table width="100%%" cellpadding="0" cellspacing="0">
                                <tr>
                                    <td align="center" style="padding: 20px 0;">
                                        <div style="background-color: #0C1014; border: 2px solid #EF454A; border-radius: 12px; padding: 20px; display: inline-block;">
                                            <span style="font-size: 36px; font-weight: bold; letter-spacing: 8px; color: #EF454A; font-family: 'Courier New', monospace;">
                                                %s
                                            </span>
                                        </div>
                                    </td>
                                </tr>
                            </table>
                            
                            <p style="margin: 30px 0 0 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                This code will expire in <strong style="color: #E5E7EB;">10 minutes</strong>.
                            </p>
                            
                            <p style="margin: 20px 0 0 0; color: #EF454A; font-size: 14px; line-height: 20px; font-weight: bold;">
                                ⚠️ If you didn't request this reset, please secure your account immediately.
                            </p>
                        </td>
                    </tr>
                    
                    <!-- Footer -->
                    <tr>
                        <td style="background-color: #0C1014; padding: 30px; text-align: center; border-top: 1px solid #2F3336;">
                            <p style="margin: 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                © 2025 Tyrian Trade. All rights reserved.
                            </p>
                            <p style="margin: 10px 0 0 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                This is an automated message, please do not reply.
                            </p>
                        </td>
                    </tr>
                </table>
            </td>
        </tr>
    </table>
</body>
</html>
`, code)

	text := fmt.Sprintf(`
Reset Your Password - Tyrian Trade

We received a request to reset your password for your Tyrian Trade account.

Your password reset code is: %s

This code will expire in 10 minutes.

⚠️ If you didn't request this reset, please secure your account immediately.

© 2025 Tyrian Trade. All rights reserved.
`, code)

	return c.SendEmail(to, subject, html, text)
}

// Send2FAEmail sends 2FA verification code
func (c *SESClient) Send2FAEmail(to, code string) error {
	subject := "Your 2FA Code - Tyrian Trade"

	html := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>2FA Verification</title>
</head>
<body style="margin: 0; padding: 0; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif; background-color: #0C1014; color: #E5E7EB;">
    <table width="100%%" cellpadding="0" cellspacing="0" style="background-color: #0C1014; padding: 40px 20px;">
        <tr>
            <td align="center">
                <table width="100%%" cellpadding="0" cellspacing="0" style="max-width: 600px; background-color: #181B22; border-radius: 16px; overflow: hidden; border: 1px solid #2F3336;">
                    <!-- Header -->
                    <tr>
                        <td style="background: linear-gradient(135deg, #2EBD85 0%%, #1E8A5F 100%%); padding: 40px 20px; text-align: center;">
                            <h1 style="margin: 0; color: #FFFFFF; font-size: 28px; font-weight: bold;">
                                🔐 Two-Factor Authentication
                            </h1>
                        </td>
                    </tr>
                    
                    <!-- Content -->
                    <tr>
                        <td style="padding: 40px 30px;">
                            <p style="margin: 0 0 20px 0; color: #E5E7EB; font-size: 16px; line-height: 24px;">
                                Someone is trying to sign in to your <strong>Tyrian Trade</strong> account.
                            </p>
                            
                            <p style="margin: 0 0 30px 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                Enter this code to complete your sign-in:
                            </p>
                            
                            <!-- 2FA Code -->
                            <table width="100%%" cellpadding="0" cellspacing="0">
                                <tr>
                                    <td align="center" style="padding: 20px 0;">
                                        <div style="background-color: #0C1014; border: 2px solid #2EBD85; border-radius: 12px; padding: 20px; display: inline-block;">
                                            <span style="font-size: 36px; font-weight: bold; letter-spacing: 8px; color: #2EBD85; font-family: 'Courier New', monospace;">
                                                %s
                                            </span>
                                        </div>
                                    </td>
                                </tr>
                            </table>
                            
                            <p style="margin: 30px 0 0 0; color: #B0B0B0; font-size: 14px; line-height: 20px;">
                                This code will expire in <strong style="color: #E5E7EB;">5 minutes</strong>.
                            </p>
                            
                            <p style="margin: 20px 0 0 0; color: #EF454A; font-size: 14px; line-height: 20px; font-weight: bold;">
                                ⚠️ If this wasn't you, your account may be compromised. Change your password immediately.
                            </p>
                        </td>
                    </tr>
                    
                    <!-- Footer -->
                    <tr>
                        <td style="background-color: #0C1014; padding: 30px; text-align: center; border-top: 1px solid #2F3336;">
                            <p style="margin: 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                © 2025 Tyrian Trade. All rights reserved.
                            </p>
                            <p style="margin: 10px 0 0 0; color: #6C7280; font-size: 12px; line-height: 18px;">
                                This is an automated message, please do not reply.
                            </p>
                        </td>
                    </tr>
                </table>
            </td>
        </tr>
    </table>
</body>
</html>
`, code)

	text := fmt.Sprintf(`
Two-Factor Authentication - Tyrian Trade

Someone is trying to sign in to your Tyrian Trade account.

Your 2FA code is: %s

This code will expire in 5 minutes.

⚠️ If this wasn't you, your account may be compromised. Change your password immediately.

© 2025 Tyrian Trade. All rights reserved.
`, code)

	return c.SendEmail(to, subject, html, text)
}
