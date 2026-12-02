package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func main() {
	token := os.Getenv("TELEGRAM_BOT_TOKEN")
	if token == "" {
		log.Fatal("Переменная окружения TELEGRAM_BOT_TOKEN не задана")
	}

	adminIDStr := os.Getenv("ADMIN_TELEGRAM_ID")
	if adminIDStr == "" {
		log.Fatal("Переменная окружения ADMIN_TELEGRAM_ID не задана")
	}

	adminID, err := strconv.ParseInt(adminIDStr, 10, 64)
	if err != nil {
		log.Fatalf("Некорректный ADMIN_TELEGRAM_ID: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	db, err := openDatabase(ctx)
	if err != nil {
		log.Fatalf("Не удалось инициализировать базу данных: %v", err)
	}
	defer db.Close()

	b, err := bot.New(token)
	if err != nil {
		log.Fatalf("Не удалось создать Telegram-бота: %v", err)
	}

	b.RegisterHandler(
		bot.HandlerTypeMessageText,
		"/start",
		bot.MatchTypeExact,
		func(ctx context.Context, b *bot.Bot, update *models.Update) {
			startHandler(ctx, b, update, adminID)
		},
	)

	b.RegisterHandler(
		bot.HandlerTypeMessageText,
		"Посмотреть расписание",
		bot.MatchTypeExact,
		func(ctx context.Context, b *bot.Bot, update *models.Update) {
			viewScheduleHandler(ctx, b, update, db)
		},
	)

	for _, scheduleText := range []string{
		"Настроить расписание", "Редактировать расписание",
		"Понедельник", "Вторник", "Среда", "Четверг",
		"Пятница", "Суббота", "Воскресенье",
		"Рабочий", "Выходной", "Назад",
	} {
		b.RegisterHandler(
			bot.HandlerTypeMessageText,
			scheduleText,
			bot.MatchTypeExact,
			func(ctx context.Context, b *bot.Bot, update *models.Update) {
				handleScheduleText(ctx, b, update, db, adminID)
			},
		)
	}

	log.Println("Бот запущен и ожидает сообщения...")
	b.Start(ctx)
}

func startHandler(ctx context.Context, b *bot.Bot, update *models.Update, adminID int64) {
	if update.Message == nil {
		return
	}

	userID := update.Message.From.ID
	role := getUserRole(userID, adminID)
	log.Printf("Пользователь %d: роль %s", userID, role)

	text := "Привет! Я бот для записи на услуги мастера. Скоро здесь появится возможность выбрать удобное время для посещения 💅"
	var replyMarkup models.ReplyMarkup

	if role == RoleAdmin {
		text = "Привет! Вы вошли как администратор. Выберите нужное действие:"
		replyMarkup = adminKeyboard()
	} else {
		replyMarkup = userKeyboard()
	}

	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      update.Message.Chat.ID,
		Text:        text,
		ReplyMarkup: replyMarkup,
	})
	if err != nil {
		log.Printf("Не удалось отправить приветствие: %v", err)
	}
}
