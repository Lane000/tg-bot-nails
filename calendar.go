package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type calendarSettings struct {
	startTime sql.NullString
	endTime   sql.NullString
	timezone  string
}

type dateOverride struct {
	isWorking sql.NullInt64
	startTime sql.NullString
	endTime   sql.NullString
}

func buildCalendar(ctx context.Context, db *sql.DB) (string, error) {
	settings, err := loadCalendarSettings(ctx, db)
	if err != nil {
		return "", err
	}

	location, err := time.LoadLocation(settings.timezone)
	if err != nil {
		return "", fmt.Errorf("не удалось загрузить часовой пояс %q: %w", settings.timezone, err)
	}

	now := time.Now().In(location)
	firstMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	afterNextMonth := firstMonth.AddDate(0, 2, 0)

	weekly, err := loadWeeklySchedule(ctx, db)
	if err != nil {
		return "", err
	}

	overrides, err := loadDateOverrides(ctx, db, firstMonth, afterNextMonth)
	if err != nil {
		return "", err
	}

	var result strings.Builder
	result.WriteString("РАСПИСАНИЕ МАСТЕРА\n")
	result.WriteString("Екатеринбург (UTC+5)\n\n")

	for monthOffset := 0; monthOffset < 2; monthOffset++ {
		month := firstMonth.AddDate(0, monthOffset, 0)
		renderMonth(&result, month, location, settings, weekly, overrides)
		if monthOffset == 0 {
			result.WriteString("\n")
		}
	}

	return result.String(), nil
}

func loadCalendarSettings(ctx context.Context, db sqlQuerier) (calendarSettings, error) {
	var settings calendarSettings
	err := db.QueryRowContext(ctx, `
		SELECT standard_start_time, standard_end_time, timezone
		FROM bot_settings
		WHERE id = 1
	`).Scan(&settings.startTime, &settings.endTime, &settings.timezone)
	if err != nil {
		return settings, fmt.Errorf("не удалось получить настройки расписания: %w", err)
	}
	if settings.timezone == "" {
		return settings, fmt.Errorf("часовой пояс не задан в настройках базы данных")
	}
	return settings, nil
}

type sqlQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadWeeklySchedule(ctx context.Context, db sqlQuerier) (map[int]sql.NullInt64, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT weekday, is_working
		FROM weekly_schedule
		ORDER BY weekday
	`)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать недельное расписание: %w", err)
	}
	defer rows.Close()

	weekly := make(map[int]sql.NullInt64, 7)
	for rows.Next() {
		var weekday int
		var isWorking sql.NullInt64
		if err := rows.Scan(&weekday, &isWorking); err != nil {
			return nil, fmt.Errorf("не удалось прочитать день недели: %w", err)
		}
		weekly[weekday] = isWorking
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ошибка чтения недельного расписания: %w", err)
	}
	return weekly, nil
}

func loadDateOverrides(ctx context.Context, db sqlQuerier, from, to time.Time) (map[string]dateOverride, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT date, is_working, start_time, end_time
		FROM date_overrides
		WHERE date >= ? AND date < ?
		ORDER BY date
	`, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать индивидуальные настройки дат: %w", err)
	}
	defer rows.Close()

	overrides := make(map[string]dateOverride)
	for rows.Next() {
		var date string
		var override dateOverride
		if err := rows.Scan(&date, &override.isWorking, &override.startTime, &override.endTime); err != nil {
			return nil, fmt.Errorf("не удалось прочитать индивидуальную настройку даты: %w", err)
		}
		overrides[date] = override
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ошибка чтения индивидуальных настроек дат: %w", err)
	}
	return overrides, nil
}

func renderMonth(
	builder *strings.Builder,
	month time.Time,
	location *time.Location,
	settings calendarSettings,
	weekly map[int]sql.NullInt64,
	overrides map[string]dateOverride,
) {
	fmt.Fprintf(builder, "%s %d\n", russianMonth(month.Month()), month.Year())
	builder.WriteString("Пн  Вт  Ср  Чт  Пт  Сб  Вс\n")

	firstDay := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, location)
	offset := (int(firstDay.Weekday()) + 6) % 7
	daysInMonth := time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, location).Day()
	cellCount := ((offset + daysInMonth + 6) / 7) * 7

	for cell := 0; cell < cellCount; cell++ {
		if cell > 0 && cell%7 == 0 {
			builder.WriteString("\n")
		}
		day := cell - offset + 1
		if day < 1 || day > daysInMonth {
			builder.WriteString("    ")
			continue
		}

		date := time.Date(month.Year(), month.Month(), day, 0, 0, 0, 0, location)
		key := date.Format("2006-01-02")
		marker := calendarMarker(date, weekly, overrides[key])
		fmt.Fprintf(builder, "%02d%s ", day, marker)
	}
	builder.WriteString("\n")

	if settings.startTime.Valid && settings.endTime.Valid {
		fmt.Fprintf(builder, "Рабочий день: %s–%s\n", settings.startTime.String, settings.endTime.String)
	} else {
		builder.WriteString("Рабочий день: время не настроено\n")
	}
	builder.WriteString("● Рабочий   ○ Выходной   ◌ Не настроен\n")

	hasCustom := false
	for day := 1; day <= daysInMonth; day++ {
		date := time.Date(month.Year(), month.Month(), day, 0, 0, 0, 0, location)
		override, exists := overrides[date.Format("2006-01-02")]
		if !exists {
			continue
		}
		if override.startTime.Valid && override.endTime.Valid {
			if !hasCustom {
				builder.WriteString("Индивидуальное время:\n")
				hasCustom = true
			}
			fmt.Fprintf(builder, "• %02d число: %s–%s\n", day, override.startTime.String, override.endTime.String)
		}
	}
}

func calendarMarker(date time.Time, weekly map[int]sql.NullInt64, override dateOverride) string {
	if override.isWorking.Valid {
		if override.isWorking.Int64 == 1 {
			return "●"
		}
		return "○"
	}

	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	status, exists := weekly[weekday]
	if !exists || !status.Valid {
		return "◌"
	}
	if status.Int64 == 1 {
		return "+"
	}
	return "-"
}

func russianMonth(month time.Month) string {
	months := [...]string{
		"", "Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
		"Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь",
	}
	return months[int(month)]
}

func viewScheduleHandler(ctx context.Context, b *bot.Bot, update *models.Update, db *sql.DB) {
	if update.Message == nil {
		return
	}

	text, err := buildCalendar(ctx, db)
	if err != nil {
		log.Printf("Не удалось сформировать календарь: %v", err)
		text = "Не удалось загрузить расписание. Попробуйте позже."
	}

	_, err = b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    update.Message.Chat.ID,
		Text:      "<pre>" + text + "</pre>",
		ParseMode: models.ParseModeHTML,
	})
	if err != nil {
		log.Printf("Не удалось отправить расписание: %v", err)
	}
}
