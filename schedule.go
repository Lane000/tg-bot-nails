package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

var scheduleSelections sync.Map

var weekdayNames = map[string]int{
	"Понедельник": 1,
	"Вторник":     2,
	"Среда":       3,
	"Четверг":     4,
	"Пятница":     5,
	"Суббота":     6,
	"Воскресенье": 7,
}

var weekdayLabels = [...]string{
	"",
	"Понедельник",
	"Вторник",
	"Среда",
	"Четверг",
	"Пятница",
	"Суббота",
	"Воскресенье",
}

func handleScheduleText(ctx context.Context, b *bot.Bot, update *models.Update, db *sql.DB, adminID int64) {
	if update.Message == nil {
		return
	}

	message := update.Message
	if message.From.ID != adminID {
		return
	}

	chatID := message.Chat.ID
	text := message.Text

	if text == "Настроить расписание" || text == "Редактировать расписание" {
		scheduleSelections.Delete(message.From.ID)
		sendWeekdaySelection(ctx, b, db, chatID, "")
		return
	}

	if text == "Назад" {
		if _, ok := dateFlowSelections.Load(message.From.ID); ok {
			dateFlowSelections.Delete(message.From.ID)
			sendDateManagementMenu(ctx, b, chatID, "")
			return
		}
		scheduleSelections.Delete(message.From.ID)
		_, err := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:      chatID,
			Text:        "Вы вернулись в главное меню.",
			ReplyMarkup: adminKeyboard(),
		})
		if err != nil {
			log.Printf("Не удалось вернуться в главное меню: %v", err)
		}
		return
	}

	if weekday, ok := weekdayNames[text]; ok {
		scheduleSelections.Store(message.From.ID, weekday)
		sendWeekdayOptions(ctx, b, db, chatID, weekday)
		return
	}

	if text == "Рабочий" || text == "Выходной" {
		selected, ok := scheduleSelections.Load(message.From.ID)
		if !ok {
			return
		}

		weekday, ok := selected.(int)
		if !ok || weekday < 1 || weekday > 7 {
			scheduleSelections.Delete(message.From.ID)
			return
		}

		isWorking := 0
		statusText := "выходным"
		if text == "Рабочий" {
			isWorking = 1
			statusText = "рабочим"
		}

		if err := saveWeekdayStatus(ctx, db, weekday, isWorking); err != nil {
			log.Printf("Не удалось сохранить расписание: %v", err)
			_, sendErr := b.SendMessage(ctx, &bot.SendMessageParams{
				ChatID: chatID,
				Text:   "Не удалось сохранить расписание. Попробуйте ещё раз.",
			})
			if sendErr != nil {
				log.Printf("Не удалось отправить сообщение об ошибке: %v", sendErr)
			}
			return
		}

		scheduleSelections.Delete(message.From.ID)
		confirmation := fmt.Sprintf("%s теперь отмечен как %s.", weekdayLabels[weekday], statusText)
		sendWeekdaySelection(ctx, b, db, chatID, confirmation)
	}
}

func sendWeekdaySelection(ctx context.Context, b *bot.Bot, db *sql.DB, chatID int64, confirmation string) {
	statuses, err := loadWeeklySchedule(ctx, db)
	if err != nil {
		log.Printf("Не удалось загрузить недельное расписание: %v", err)
		_, sendErr := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   "Не удалось загрузить расписание. Попробуйте позже.",
		})
		if sendErr != nil {
			log.Printf("Не удалось отправить сообщение об ошибке: %v", sendErr)
		}
		return
	}

	message := ""
	if confirmation != "" {
		message = confirmation + "\n\n"
	}
	message += "Выберите день недели, для которого хотите изменить расписание:\n\n"
	for day := 1; day <= 7; day++ {
		status := "не настроен"
		if value, ok := statuses[day]; ok && value.Valid {
			if value.Int64 == 1 {
				status = "рабочий"
			} else {
				status = "выходной"
			}
		}
		message += fmt.Sprintf("%s — %s\n", weekdayLabels[day], status)
	}

	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        message,
		ReplyMarkup: weekdaySelectionKeyboard(),
	})
	if err != nil {
		log.Printf("Не удалось показать дни недели: %v", err)
	}
}

func sendWeekdayOptions(ctx context.Context, b *bot.Bot, db *sql.DB, chatID int64, weekday int) {
	var status sql.NullInt64
	err := db.QueryRowContext(ctx,
		"SELECT is_working FROM weekly_schedule WHERE weekday = ?",
		weekday,
	).Scan(&status)
	if err != nil {
		log.Printf("Не удалось получить статус дня недели: %v", err)
		return
	}

	currentStatus := "не настроен"
	if status.Valid {
		if status.Int64 == 1 {
			currentStatus = "рабочий"
		} else {
			currentStatus = "выходной"
		}
	}

	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID,
		Text: fmt.Sprintf(
			"%s. Текущий статус: %s.\nВыберите новый статус:",
			weekdayLabels[weekday],
			currentStatus,
		),
		ReplyMarkup: weekdayStatusKeyboard(),
	})
	if err != nil {
		log.Printf("Не удалось показать варианты расписания: %v", err)
	}
}

func saveWeekdayStatus(ctx context.Context, db *sql.DB, weekday int, isWorking int) error {
	_, err := db.ExecContext(ctx,
		"UPDATE weekly_schedule SET is_working = ? WHERE weekday = ?",
		isWorking,
		weekday,
	)
	if err != nil {
		return fmt.Errorf("обновление дня недели: %w", err)
	}
	return nil
}

func weekdaySelectionKeyboard() *models.ReplyKeyboardMarkup {
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: "Понедельник"}, {Text: "Вторник"}},
			{{Text: "Среда"}, {Text: "Четверг"}},
			{{Text: "Пятница"}, {Text: "Суббота"}},
			{{Text: "Воскресенье"}},
			{{Text: "Назад"}},
		},
		ResizeKeyboard: true,
	}
}

func weekdayStatusKeyboard() *models.ReplyKeyboardMarkup {
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: "Рабочий"}, {Text: "Выходной"}},
			{{Text: "Назад"}},
		},
		ResizeKeyboard: true,
	}
}
