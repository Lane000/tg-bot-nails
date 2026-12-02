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

	if err := createTables(ctx, db); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

func createTables(ctx context.Context, db *sql.DB) error {
	query := `
		CREATE TABLE IF NOT EXISTS weekly_schedule (
			weekday INTEGER PRIMARY KEY CHECK (weekday BETWEEN 1 AND 7),
			is_working INTEGER CHECK (is_working IN (0, 1))
		);
	`

	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("не удалось создать таблицу weekly_schedule: %w", err)
	}

	return initializeWeeklySchedule(ctx, db)
}

func initializeWeeklySchedule(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("не удалось начать транзакцию: %w", err)
	}
	defer tx.Rollback()

	query := `INSERT OR IGNORE INTO weekly_schedule (weekday) VALUES (?)`

	for day := 1; day <= 7; day++ {
		if _, err := tx.ExecContext(ctx, query, day); err != nil {
			return fmt.Errorf("не удалось добавить день недели %d: %w", day, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("не удалось сохранить расписание: %w", err)
	}

	return nil
}
