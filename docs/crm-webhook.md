# Вебхук отмены записи

Добавьте в локальный `.env` отдельный случайный токен длиной не менее 32 символов в переменную `CRM_WEBHOOK_TOKEN`. Для подключения своей студии задайте токен сессии Booking в `CRM_BOOKING_STUDIO_TOKEN`. Значение по умолчанию относится к демостудии.

```sh
docker compose -f compose.yaml -f compose.crm.yaml up --build -d --wait
```

Для нативного запуска задайте `CRM_WEBHOOK_TOKEN` в окружении и выполните `go run ./cmd/crm-webhook`. По умолчанию шлюз слушает `127.0.0.1:8099` и обращается к Booking на `http://127.0.0.1:8081`. Адреса можно задать через `CRM_WEBHOOK_ADDR` и `BOOKING_URL`.

Откройте `http://127.0.0.1:8099/webhooks/crm/booking-canceled`, чтобы проверить доступность страницы. Для CRM используйте тот же путь на доступном ей HTTPS-адресе. Направьте HTTPS-трафик вебхука на порт шлюза.

| Поле в CRM | Значение |
| --- | --- |
| Триггер | Запись перешла в статус «Отменена» |
| Метод | `POST` |
| Путь | `/webhooks/crm/booking-canceled` |
| Заголовки | `Content-Type: application/json` и `Authorization: Bearer <CRM_WEBHOOK_TOKEN>` |
| Тело | `{"booking_id":"<ID исходной записи FreeSlot>","command_id":"<ID события отмены>" }` |

При повторной доставке отправляйте тот же `command_id`. Успешная отмена возвращает `200 {"ok":true}`. Никому не передавайте токен через URL.
