# Telegram-бот для записи к мастеру

Проект Telegram-бота на Go с использованием [go-telegram/bot](https://github.com/go-telegram/bot).

## Требования

- Go 1.18 или новее
- Токен Telegram-бота, полученный у [@BotFather](https://t.me/BotFather)
- Telegram ID администратора

## Запуск

1. Клонируйте репозиторий:

   ```bash
   git clone https://github.com/Lane000/tg-bot-nails.git
   cd tg-bot-nails
   ```

2. Установите зависимости:

   ```bash
   go mod tidy
   ```

3. Укажите токен и Telegram ID единственного администратора через переменные окружения.

   **macOS / Linux:**

   ```bash
   export TELEGRAM_BOT_TOKEN="ваш_токен_от_BotFather"
   export ADMIN_TELEGRAM_ID="ваш_telegram_id"
   ```

   **Windows PowerShell:**

   ```powershell
   $env:TELEGRAM_BOT_TOKEN="ваш_токен_от_BotFather"
   $env:ADMIN_TELEGRAM_ID="ваш_telegram_id"
   ```

4. Запустите бота:

   ```bash
   go run .
   ```

5. Откройте своего бота в Telegram и отправьте команду `/start`.

## Текущие возможности

- Запуск бота через Telegram Bot API.
- Ответ приветствием на команду `/start`.
- Получение токена и ID администратора из переменных окружения.
- Определение роли пользователя: `admin` для указанного Telegram ID, `user` для всех остальных.

## Безопасность

Не добавляйте токен бота и личные данные в исходный код или GitHub. Не передавайте токен другим людям.
