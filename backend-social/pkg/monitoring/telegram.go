package monitoring

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

// TelegramNotifier sends notifications to Telegram
type TelegramNotifier struct {
	botToken string
	chatID   string
	client   *http.Client
}

// NewTelegramNotifier creates new Telegram notifier
func NewTelegramNotifier() *TelegramNotifier {
	botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
	chatID := os.Getenv("TELEGRAM_CHAT_ID")

	if botToken == "" || chatID == "" {
		return nil
	}

	return &TelegramNotifier{
		botToken: botToken,
		chatID:   chatID,
		client:   &http.Client{},
	}
}

// SendMessage sends a message to Telegram with optional thread support
func (tn *TelegramNotifier) SendMessage(message string, threadID ...int) error {
	if tn == nil {
		return nil
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", tn.botToken)

	payload := map[string]interface{}{
		"chat_id":    tn.chatID,
		"text":       message,
		"parse_mode": "HTML",
	}

	// Add message_thread_id if provided (for Telegram Topics in groups)
	if len(threadID) > 0 && threadID[0] > 0 {
		payload["message_thread_id"] = threadID[0]
	}

	body, _ := json.Marshal(payload)
	resp, err := tn.client.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("telegram API returned status %d", resp.StatusCode)
	}

	return nil
}

// Topic IDs for Telegram group (optional - use 0 for private chat)
const (
	TopicGeneral     = 0  // General/main chat (no topic)
	TopicUsers       = 9  // 🆕 Пользователи (регистрации, верификации)
	TopicMarketplace = 10 // 📦 Marketplace (продукты, заказы)
	TopicModeration  = 11 // ⚠️ Модерация (жалобы, блокировки)
	TopicErrors      = 12 // 🔥 Ошибки и сбои
	TopicPayments    = 13 // 💰 Платежи и транзакции
	TopicDeployments = 14 // 🚀 Деплои и CI/CD
)

// NotifyUserRegistered отправляет уведомление о новой регистрации
func (tn *TelegramNotifier) NotifyUserRegistered(username, email string) {
	message := fmt.Sprintf("🆕 <b>Новая регистрация</b>\n\nUsername: %s\nEmail: %s", username, email)
	tn.SendMessage(message, TopicUsers)
}

// NotifyProductCreated отправляет уведомление о новом продукте
func (tn *TelegramNotifier) NotifyProductCreated(productName, category, sellerID string) {
	message := fmt.Sprintf("📦 <b>Новый продукт</b>\n\nНазвание: %s\nКатегория: %s\nПродавец ID: %s", productName, category, sellerID)
	tn.SendMessage(message, TopicMarketplace)
}

// NotifyComplaint отправляет уведомление о жалобе
func (tn *TelegramNotifier) NotifyComplaint(complaintID, reason, postID string) {
	message := fmt.Sprintf("⚠️ <b>Новая жалоба</b>\n\nID: %s\nПричина: %s\nПост ID: %s", complaintID, reason, postID)
	tn.SendMessage(message, TopicModeration)
}

// NotifyError отправляет уведомление об ошибке
func (tn *TelegramNotifier) NotifyError(errorType, errorMessage string) {
	message := fmt.Sprintf("🔥 <b>КРИТИЧЕСКАЯ ОШИБКА</b>\n\nТип: %s\nСообщение: %s", errorType, errorMessage)
	tn.SendMessage(message, TopicErrors)
}

// NotifyServiceDown уведомление о падении сервиса
func (tn *TelegramNotifier) NotifyServiceDown(serviceName string) {
	message := fmt.Sprintf("🚨 <b>СЕРВИС УПАЛ</b>\n\nСервис: %s\nТребуется срочная проверка!", serviceName)
	tn.SendMessage(message, TopicErrors)
}

// NotifyPayment уведомление о платеже
func (tn *TelegramNotifier) NotifyPayment(amount float64, currency, userID, description string) {
	message := fmt.Sprintf("💰 <b>Новый платеж</b>\n\nСумма: %.2f %s\nПользователь: %s\nОписание: %s", amount, currency, userID, description)
	tn.SendMessage(message, TopicPayments)
}

// NotifySubscription уведомление о подписке
func (tn *TelegramNotifier) NotifySubscription(subscriberID, creatorID, plan string, amount float64) {
	message := fmt.Sprintf("🔔 <b>Новая подписка</b>\n\nПодписчик: %s\nКреатор: %s\nПлан: %s\nСумма: $%.2f/мес", subscriberID, creatorID, plan, amount)
	tn.SendMessage(message, TopicPayments)
}

// NotifyWithdrawal уведомление о выводе средств
func (tn *TelegramNotifier) NotifyWithdrawal(userID string, amount float64, currency, status string) {
	message := fmt.Sprintf("💸 <b>Запрос на вывод</b>\n\nПользователь: %s\nСумма: %.2f %s\nСтатус: %s", userID, amount, currency, status)
	tn.SendMessage(message, TopicPayments)
}

// NotifyOrder уведомление о новом заказе
func (tn *TelegramNotifier) NotifyOrder(orderID, productName, buyerID string, amount float64) {
	message := fmt.Sprintf("🛒 <b>Новый заказ</b>\n\nЗаказ ID: %s\nПродукт: %s\nПокупатель: %s\nСумма: $%.2f", orderID, productName, buyerID, amount)
	tn.SendMessage(message, TopicMarketplace)
}

// NotifySellerVerification уведомление о заявке на верификацию
func (tn *TelegramNotifier) NotifySellerVerification(userID, username, status string) {
	emoji := "📋"
	if status == "approved" {
		emoji = "✅"
	} else if status == "rejected" {
		emoji = "❌"
	}
	message := fmt.Sprintf("%s <b>Seller Verification: %s</b>\n\nПользователь: %s (ID: %s)", emoji, status, username, userID)
	tn.SendMessage(message, TopicUsers)
}

// NotifyHighValueTransaction уведомление о крупной транзакции
func (tn *TelegramNotifier) NotifyHighValueTransaction(amount float64, currency, userID, txType string) {
	message := fmt.Sprintf("💎 <b>КРУПНАЯ ТРАНЗАКЦИЯ</b>\n\nСумма: %.2f %s\nПользователь: %s\nТип: %s", amount, currency, userID, txType)
	tn.SendMessage(message, TopicPayments)
}

// NotifyServiceStarted уведомление о запуске сервиса
func (tn *TelegramNotifier) NotifyServiceStarted(serviceName, environment, version string) {
	emoji := "🟢"
	message := fmt.Sprintf(
		"%s <b>СЕРВИС ЗАПУЩЕН</b>\n\n"+
			"Сервис: <code>%s</code>\n"+
			"Окружение: <code>%s</code>\n"+
			"Версия: <code>%s</code>\n"+
			"Время: %s",
		emoji, serviceName, environment, version,
		time.Now().Format("15:04:05 02.01.2006"),
	)
	tn.SendMessage(message, TopicDeployments)
}
