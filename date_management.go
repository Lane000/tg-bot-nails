package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type dateFlowState struct {
	step      string
	date      time.Time
	startTime string
}

var dateFlowSelections sync.Map

var dateButtonPattern = regexp.MustCompile(`^\d{2}\.\d{2}\.\d{4}$`)

func handleDateManagementText(ctx context.Context, b *bot.Bot, update *models.Update, db *sql.DB, adminID int64) {
	if update.Message == nil || update.Message.From.ID != adminID {
		return
	}

	userID := update.Message.From.ID
	chatID := update.Message.Chat.ID
	text := update.Message.Text

	switch text {
	case "Управление датами":
		dateFlowSelections.Delete(userID)
		sendDateManagementMenu(ctx, b, chatID, "")
	case "Изменить часы на дату", "Добавить внеплановый выходной":
		step := "select_hours_date"
		if text == "Добавить внеплановый выходной" {
			step = "select_holiday_date"
		}
		dateFlowSelections.Store(userID, dateFlowState{step: step})
		sendWorkingDateList(ctx, b, db, chatID, userID, step)
	case "Вернуть выходной в рабочий день":
		dateFlowSelections.Store(userID, dateFlowState{step: "select_restore_date"})
		sendManualHolidayList(ctx, b, db, chatID, userID)
	case "Назад":
		dateFlowSelections.Delete(userID)
		_, err := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID, Text: "Вы вернулись в главное меню.", ReplyMarkup: adminKeyboard(),
		})
		if err != nil {
			log.Printf("Не удалось вернуться в главное меню: %v", err)
		}
	case "Изменить часы работы":
		stateValue, ok := dateFlowSelections.Load(userID)
		if !ok {
			return
		}
		state := stateValue.(dateFlowState)
		if state.step != "selected_working_date" {
			return
		}
		state.step = "await_start_time"
		dateFlowSelections.Store(userID, state)
		sendDatePrompt(ctx, b, chatID, "Введите время начала работы в формате ЧЧ:ММ (например, 10:00).")
	case "Сделать выходным":
		stateValue, ok := dateFlowSelections.Load(userID)
		if !ok {
			return
		}
		state := stateValue.(dateFlowState)
		if state.step != "selected_working_date" {
			return
		}
		if err := markDateAsHoliday(ctx, db, state.date); err != nil {
			if err == errDateHasAppointments {
				sendDatePrompt(ctx, b, chatID, "На эту дату уже есть активные записи. Сначала перенесите или отмените их, затем попробуйте снова.")
				return
			}
			log.Printf("Не удалось установить внеплановый выходной: %v", err)
			sendDatePrompt(ctx, b, chatID, "Не удалось сохранить выходной. Попробуйте позже.")
			return
		}
		dateFlowSelections.Delete(userID)
		sendDateManagementMenu(ctx, b, chatID, fmt.Sprintf("%s отмечена как внеплановый выходной.", state.date.Format("02.01.2006")))
	case "Вернуть стандартное время":
		stateValue, ok := dateFlowSelections.Load(userID)
		if !ok {
			return
		}
		state := stateValue.(dateFlowState)
		if state.step != "selected_working_date" {
			return
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM date_overrides WHERE date = ?", state.date.Format("2006-01-02")); err != nil {
			log.Printf("Не удалось удалить индивидуальные часы: %v", err)
			sendDatePrompt(ctx, b, chatID, "Не удалось вернуть стандартное расписание. Попробуйте позже.")
			return
		}
		dateFlowSelections.Delete(userID)
		sendDateManagementMenu(ctx, b, chatID, fmt.Sprintf("Для %s снова действует недельное расписание.", state.date.Format("02.01.2006")))
	}
}

func handleDateButton(ctx context.Context, b *bot.Bot, update *models.Update, db *sql.DB, adminID int64) {
	if update.Message == nil || update.Message.From.ID != adminID {
		return
	}
	userID := update.Message.From.ID
	value, ok := dateFlowSelections.Load(userID)
	if !ok {
		return
	}
	state, ok := value.(dateFlowState)
	if !ok {
		dateFlowSelections.Delete(userID)
		return
	}

	selectedDate, err := time.ParseInLocation("02.01.2006", update.Message.Text, time.UTC)
	if err != nil {
		return
	}
	switch state.step {
	case "select_hours_date", "select_holiday_date":
		availableDates, err := loadWorkingDates(ctx, db)
		if err != nil || !containsDate(availableDates, selectedDate) {
			sendDatePrompt(ctx, b, update.Message.Chat.ID, "Этой даты нет в списке рабочих дней. Выберите дату с помощью кнопок.")
			return
		}
	case "select_restore_date":
		availableDates, err := loadManualHolidays(ctx, db)
		if err != nil || !containsDate(availableDates, selectedDate) {
			sendDatePrompt(ctx, b, update.Message.Chat.ID, "Этой даты нет в списке внеплановых выходных. Выберите дату с помощью кнопок.")
			return
		}
	default:
		return
	}
	state.date = selectedDate

	switch state.step {
	case "select_hours_date", "select_holiday_date":
		state.step = "selected_working_date"
		dateFlowSelections.Store(userID, state)
		sendSelectedWorkingDate(ctx, b, db, update.Message.Chat.ID, selectedDate)
	case "select_restore_date":
		if _, err := db.ExecContext(ctx, "DELETE FROM date_overrides WHERE date = ? AND is_working = 0", selectedDate.Format("2006-01-02")); err != nil {
			log.Printf("Не удалось отменить внеплановый выходной: %v", err)
			sendDatePrompt(ctx, b, update.Message.Chat.ID, "Не удалось восстановить расписание. Попробуйте позже.")
			return
		}
		dateFlowSelections.Delete(userID)
		sendDateManagementMenu(ctx, b, update.Message.Chat.ID, fmt.Sprintf("%s снова следует недельному расписанию.", selectedDate.Format("02.01.2006")))
	}
}

func handleDateTimeInput(ctx context.Context, b *bot.Bot, update *models.Update, db *sql.DB, adminID int64) {
	if update.Message == nil || update.Message.From.ID != adminID {
		return
	}
	userID := update.Message.From.ID
	value, ok := dateFlowSelections.Load(userID)
	if !ok {
		return
	}
	state, ok := value.(dateFlowState)
	if !ok {
		return
	}

	input := strings.TrimSpace(update.Message.Text)
	parsed, err := time.Parse("15:04", input)
	if err != nil || parsed.Format("15:04") != input {
		sendDatePrompt(ctx, b, update.Message.Chat.ID, "Неверный формат времени. Введите время в формате ЧЧ:ММ, например 09:30.")
		return
	}

	if state.step == "await_start_time" {
		state.startTime = input
		state.step = "await_end_time"
		dateFlowSelections.Store(userID, state)
		sendDatePrompt(ctx, b, update.Message.Chat.ID, "Введите время окончания работы в формате ЧЧ:ММ (например, 19:00).")
		return
	}

	if state.step != "await_end_time" {
		return
	}
	if input <= state.startTime {
		sendDatePrompt(ctx, b, update.Message.Chat.ID, "Время окончания должно быть позже времени начала. Введите время окончания ещё раз.")
		return
	}

	if err := saveDateWorkingHours(ctx, db, state.date, state.startTime, input); err != nil {
		log.Printf("Не удалось сохранить индивидуальные часы работы: %v", err)
		sendDatePrompt(ctx, b, update.Message.Chat.ID, "Не удалось сохранить индивидуальное время. Попробуйте позже.")
		return
	}

	dateFlowSelections.Delete(userID)
	sendDateManagementMenu(ctx, b, update.Message.Chat.ID, fmt.Sprintf(
		"Для %s установлено время работы %s–%s.",
		state.date.Format("02.01.2006"), state.startTime, input,
	))
}

func sendDateManagementMenu(ctx context.Context, b *bot.Bot, chatID int64, notice string) {
	message := "Управление рабочими датами. Выберите действие:"
	if notice != "" {
		message = notice + "\n\n" + message
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID, Text: message, ReplyMarkup: dateManagementKeyboard(),
	})
	if err != nil {
		log.Printf("Не удалось показать управление датами: %v", err)
	}
}

func sendWorkingDateList(ctx context.Context, b *bot.Bot, db *sql.DB, chatID int64, userID int64, step string) {
	dates, err := loadWorkingDates(ctx, db)
	if err != nil {
		log.Printf("Не удалось загрузить рабочие даты: %v", err)
		sendDatePrompt(ctx, b, chatID, "Не удалось загрузить даты. Попробуйте позже.")
		return
	}
	if len(dates) == 0 {
		dateFlowSelections.Delete(userID)
		sendDatePrompt(ctx, b, chatID, "В текущем и следующем месяце нет настроенных рабочих дат.")
		return
	}

	var message strings.Builder
	if step == "select_hours_date" {
		message.WriteString("Выберите рабочую дату, для которой нужно изменить часы:")
	} else {
		message.WriteString("Выберите рабочую дату, которую нужно сделать выходным:")
	}
	keyboard := dateListKeyboard(dates)
	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID, Text: message.String(), ReplyMarkup: keyboard,
	})
	if err != nil {
		log.Printf("Не удалось показать список рабочих дат: %v", err)
	}
}

func sendManualHolidayList(ctx context.Context, b *bot.Bot, db *sql.DB, chatID int64, userID int64) {
	dates, err := loadManualHolidays(ctx, db)
	if err != nil {
		log.Printf("Не удалось загрузить внеплановые выходные: %v", err)
		sendDatePrompt(ctx, b, chatID, "Не удалось загрузить внеплановые выходные. Попробуйте позже.")
		return
	}
	if len(dates) == 0 {
		dateFlowSelections.Delete(userID)
		sendDatePrompt(ctx, b, chatID, "Нет внеплановых выходных, которые можно вернуть в рабочие дни.")
		return
	}
	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID,
		Text: "Выберите внеплановый выходной, который нужно вернуть к недельному расписанию:",
		ReplyMarkup: dateListKeyboard(dates),
	})
	if err != nil {
		log.Printf("Не удалось показать список внеплановых выходных: %v", err)
	}
}

func sendSelectedWorkingDate(ctx context.Context, b *bot.Bot, db *sql.DB, chatID int64, date time.Time) {
	var startTime, endTime sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT start_time, end_time FROM date_overrides WHERE date = ?
	`, date.Format("2006-01-02")).Scan(&startTime, &endTime)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("Не удалось загрузить часы даты: %v", err)
		sendDatePrompt(ctx, b, chatID, "Не удалось загрузить настройки выбранной даты.")
		return
	}

	message := fmt.Sprintf("Выбрана дата %s.", date.Format("02.01.2006"))
	if startTime.Valid && endTime.Valid {
		message += fmt.Sprintf("\nИндивидуальное время: %s–%s.", startTime.String, endTime.String)
	} else {
		settings, settingsErr := loadCalendarSettings(ctx, db)
		if settingsErr == nil && settings.startTime.Valid && settings.endTime.Valid {
			message += fmt.Sprintf("\nСтандартное время: %s–%s.", settings.startTime.String, settings.endTime.String)
		} else {
			message += "\nСтандартное время пока не настроено."
		}
	}
	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID, Text: message, ReplyMarkup: selectedDateKeyboard(startTime.Valid && endTime.Valid),
	})
	if err != nil {
		log.Printf("Не удалось показать действия для даты: %v", err)
	}
}

func loadWorkingDates(ctx context.Context, db *sql.DB) ([]time.Time, error) {
	settings, err := loadCalendarSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(settings.timezone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(location)
	firstMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	afterNextMonth := firstMonth.AddDate(0, 2, 0)

	weekly, err := loadWeeklySchedule(ctx, db)
	if err != nil {
		return nil, err
	}
	overrides, err := loadDateOverrides(ctx, db, firstMonth, afterNextMonth)
	if err != nil {
		return nil, err
	}

	var dates []time.Time
	for date := now; date.Before(afterNextMonth); date = date.AddDate(0, 0, 1) {
		key := date.Format("2006-01-02")
		override := overrides[key]
		working := false
		if override.isWorking.Valid {
			working = override.isWorking.Int64 == 1
		} else {
			weekday := int(date.Weekday())
			if weekday == 0 {
				weekday = 7
			}
			status := weekly[weekday]
			working = status.Valid && status.Int64 == 1
		}
		if working {
			dates = append(dates, date)
		}
	}
	return dates, nil
}

func loadManualHolidays(ctx context.Context, db *sql.DB) ([]time.Time, error) {
	settings, err := loadCalendarSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(settings.timezone)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(location)
	firstMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	afterNextMonth := firstMonth.AddDate(0, 2, 0)

	rows, err := db.QueryContext(ctx, `
		SELECT date FROM date_overrides
		WHERE date >= ? AND date < ? AND is_working = 0
		ORDER BY date
	`, now.Format("2006-01-02"), afterNextMonth.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dates []time.Time
	for rows.Next() {
		var dateText string
		if err := rows.Scan(&dateText); err != nil {
			return nil, err
		}
		date, err := time.ParseInLocation("2006-01-02", dateText, location)
		if err != nil {
			return nil, err
		}
		dates = append(dates, date)
	}
	return dates, rows.Err()
}

func markDateAsHoliday(ctx context.Context, db *sql.DB, date time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM appointments
		WHERE local_date = ? AND status = 'booked'
	`, date.Format("2006-01-02")).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return errDateHasAppointments
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO date_overrides (date, is_working, start_time, end_time)
		VALUES (?, 0, NULL, NULL)
		ON CONFLICT(date) DO UPDATE SET
			is_working = 0, start_time = NULL, end_time = NULL
	`, date.Format("2006-01-02"))
	if err != nil {
		return err
	}
	return tx.Commit()
}

var errDateHasAppointments = fmt.Errorf("date has active appointments")

func saveDateWorkingHours(ctx context.Context, db *sql.DB, date time.Time, startTime, endTime string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO date_overrides (date, is_working, start_time, end_time)
		VALUES (?, 1, ?, ?)
		ON CONFLICT(date) DO UPDATE SET
			is_working = 1, start_time = excluded.start_time, end_time = excluded.end_time
	`, date.Format("2006-01-02"), startTime, endTime)
	return err
}

func dateListKeyboard(dates []time.Time) *models.ReplyKeyboardMarkup {
	rows := make([][]models.KeyboardButton, 0, (len(dates)+1)/2+1)
	for i := 0; i < len(dates); i += 2 {
		row := []models.KeyboardButton{{Text: dates[i].Format("02.01.2006")}}
		if i+1 < len(dates) {
			row = append(row, models.KeyboardButton{Text: dates[i+1].Format("02.01.2006")})
		}
		rows = append(rows, row)
	}
	rows = append(rows, []models.KeyboardButton{{Text: "Назад"}})
	return &models.ReplyKeyboardMarkup{Keyboard: rows, ResizeKeyboard: true}
}

func dateManagementKeyboard() *models.ReplyKeyboardMarkup {
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{{Text: "Изменить часы на дату"}},
			{{Text: "Добавить внеплановый выходной"}},
			{{Text: "Вернуть выходной в рабочий день"}},
			{{Text: "Назад"}},
		},
		ResizeKeyboard: true,
	}
}

func selectedDateKeyboard(hasCustomHours bool) *models.ReplyKeyboardMarkup {
	rows := [][]models.KeyboardButton{
		{{Text: "Изменить часы работы"}},
		{{Text: "Сделать выходным"}},
	}
	if hasCustomHours {
		rows = append(rows, []models.KeyboardButton{{Text: "Вернуть стандартное время"}})
	}
	rows = append(rows, []models.KeyboardButton{{Text: "Назад"}})
	return &models.ReplyKeyboardMarkup{Keyboard: rows, ResizeKeyboard: true}
}

func sendDatePrompt(ctx context.Context, b *bot.Bot, chatID int64, message string) {
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: message})
	if err != nil {
		log.Printf("Не удалось отправить подсказку по дате: %v", err)
	}
}

func containsDate(dates []time.Time, target time.Time) bool {
	targetText := target.Format("2006-01-02")
	for _, date := range dates {
		if date.Format("2006-01-02") == targetText {
			return true
		}
	}
	return false
}
