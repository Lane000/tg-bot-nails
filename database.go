package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

func openDatabase(ctx context.Context) (*sql.DB, error) {
	if err := os.MkdirAll("data", 0755); err != nil {
		return nil, fmt.Errorf("не удалось создать директорию data: %w", err)
	}

	db, err := sql.Open("sqlite", "data/bot.db")
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть базу данных: %w", err)
	}

	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("не удалось подключиться к базе данных: %w", err)
	}

	// SQLite хранит настройки внешних ключей на уровне соединения.
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		return nil, fmt.Errorf("не удалось включить проверку внешних ключей: %w", err)
	}

	if err := createTables(ctx, db); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

// createTables выполняет идемпотентную миграцию схемы.
// Существующие таблицы и данные не удаляются.
func createTables(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("не удалось начать миграцию базы данных: %w", err)
	}
	defer tx.Rollback()

	statements := []string{
		`CREATE TABLE IF NOT EXISTS weekly_schedule (
			weekday INTEGER PRIMARY KEY CHECK (weekday BETWEEN 1 AND 7),
			is_working INTEGER CHECK (is_working IN (0, 1))
		)`,
		`CREATE TABLE IF NOT EXISTS bot_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			standard_start_time TEXT,
			standard_end_time TEXT,
			appointment_duration_minutes INTEGER NOT NULL DEFAULT 90
				CHECK (appointment_duration_minutes > 0 AND appointment_duration_minutes <= 1440),
			timezone TEXT,
			CHECK (
				(standard_start_time IS NULL AND standard_end_time IS NULL)
				OR (
					standard_start_time IS NOT NULL
					AND standard_end_time IS NOT NULL
					AND length(standard_start_time) = 5
					AND length(standard_end_time) = 5
					AND standard_start_time < standard_end_time
				)
			)
		)`,
		`CREATE TABLE IF NOT EXISTS date_overrides (
			date TEXT PRIMARY KEY,
			is_working INTEGER CHECK (is_working IN (0, 1)),
			start_time TEXT,
			end_time TEXT,
			CHECK (
				(start_time IS NULL AND end_time IS NULL)
				OR (
					is_working IS 1
					AND start_time IS NOT NULL
					AND end_time IS NOT NULL
					AND length(start_time) = 5
					AND length(end_time) = 5
					AND start_time < end_time
				)
			)
		)`,
		`CREATE TABLE IF NOT EXISTS appointments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			customer_telegram_id INTEGER NOT NULL CHECK (customer_telegram_id > 0),
			local_date TEXT NOT NULL,
			start_at_utc INTEGER NOT NULL,
			end_at_utc INTEGER NOT NULL,
			duration_minutes INTEGER NOT NULL CHECK (duration_minutes > 0),
			status TEXT NOT NULL DEFAULT 'booked'
				CHECK (status IN ('booked', 'cancelled', 'rescheduled')),
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			rescheduled_to_id INTEGER UNIQUE,
			FOREIGN KEY (rescheduled_to_id) REFERENCES appointments(id),
			CHECK (end_at_utc > start_at_utc),
			CHECK (
				(status = 'rescheduled' AND rescheduled_to_id IS NOT NULL)
				OR (status != 'rescheduled' AND rescheduled_to_id IS NULL)
			)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_appointments_date
			ON appointments(local_date)`,
		`CREATE INDEX IF NOT EXISTS idx_appointments_customer_status
			ON appointments(customer_telegram_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_appointments_active_time
			ON appointments(start_at_utc, end_at_utc)
			WHERE status = 'booked'`,
		`CREATE TABLE IF NOT EXISTS master_info (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			content TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL
		)`,
	}

	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("не удалось создать структуру базы данных: %w", err)
		}
	}

	// Добавляем дни недели только при первом запуске.
	for day := 1; day <= 7; day++ {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO weekly_schedule (weekday) VALUES (?)`,
			day,
		); err != nil {
			return fmt.Errorf("не удалось добавить день недели %d: %w", day, err)
		}
	}

	// Значение 90 минут используется по умолчанию. При повторном запуске
	// существующая настройка не перезаписывается.
	if _, err := tx.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO bot_settings (id, appointment_duration_minutes) VALUES (1, 90)`,
	); err != nil {
		return fmt.Errorf("не удалось создать настройки бота: %w", err)
	}

	// Сохраняем часовой пояс мастера. Не перезаписываем его,
	// если администратор изменит настройку в будущем.
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE bot_settings SET timezone = ? WHERE id = 1 AND (timezone IS NULL OR timezone = '')`,
		"Asia/Yekaterinburg",
	); err != nil {
		return fmt.Errorf("не удалось установить часовой пояс мастера: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("не удалось сохранить миграцию базы данных: %w", err)
	}

	return nil
}
