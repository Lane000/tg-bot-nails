package main

import "github.com/go-telegram/bot/models"

func adminKeyboard() *models.ReplyKeyboardMarkup {
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{
				{Text: "Посмотреть расписание"},
				{Text: "Настроить расписание"},
			},
			{
				{Text: "Управление датами"},
			},
			{
				{Text: "Посмотреть записи"},
				{Text: "Отменить запись"},
			},
			{
				{Text: "Информация"},
				{Text: "Редактировать информацию"},
			},
		},
		ResizeKeyboard: true,
	}
}

func userKeyboard() *models.ReplyKeyboardMarkup {
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{
				{Text: "Посмотреть расписание"},
			},
		},
		ResizeKeyboard: true,
	}
}
