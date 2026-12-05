# Свободное место

Шаблон для четырёх участников. Гость ведёт переписку и получает предложения в React-приложении. Студия видит расписание и отменяет исходные записи. Booking отвечает за места и предоплату, Agent хранит историю, отдельный воркер доставляет события между ними.

## Запуск всей системы

Из корня репозитория запустите команду. Нужен Docker с Compose v2 или новее.

```sh
docker compose up --build -d --wait
```

| Что открыть | Адрес по умолчанию |
|---|---|
| Чат гостя | [localhost:5173](http://localhost:5173/) |
| Кабинет студии | [localhost:5173/studio](http://localhost:5173/studio) |
| Swagger UI с работающим Try it out | [localhost:5173/swagger/](http://localhost:5173/swagger/) |
| Booking API и Agent API | [Booking health](http://localhost:8081/healthz) · [Agent health](http://localhost:8082/healthz) |
| Спецификация из запущенного сервиса | [openapi.json](http://localhost:5173/api/openapi.json) |

Compose подготовит PostgreSQL, схемы `booking` и `agent` с отдельными ролями входа `booking_dev` и `agent_dev`, применит миграции и загрузит две исходные записи в пятничное занятие. `docker compose down` остановит сервисы и сохранит данные. Для других портов скопируйте [.env.example](.env.example) в `.env` перед запуском. В браузере используйте соответствующий `WEB_PORT`.

## Чат с LLM

В локальном `.env` задайте `LLM_API_KEY` для AITUNNEL. Compose передаёт ключ только Agent.
По умолчанию используются `https://api.aitunnel.ru/v1` и `deepseek-v4.1-flash-1017`.
После изменения настроек пересоздайте контейнер Agent.
Каталог и время Agent получает из Booking по гостевой сессии. Для второй студии используется её гостевая ссылка.

Напишите «Вдвоём на гончарный круг в будни после семи, до 3000» и ответьте на вопрос о бюджете.
Agent сохраняет черновик и отправляет заявку в Booking после сбора обязательных условий.
После двух отмен в кабинете появится карточка. На «Посмотри субботу после четырёх до 5500 за двоих, иначе оставь пятницу»
Agent проверит варианты в Booking. Выбор номера запрашивает актуальное предложение, а кнопка Checkout отдельно принимает его.
На «Я уже оплатил?» Agent запрашивает статус существующего счёта.

## Что можно попробовать через Swagger

1. В Swagger нажмите **Authorize**. Для `Service` введите `local-service` или значение `SERVICE_TOKEN`. Создайте заявку через `POST /internal/wait-requests` с примером тела из Swagger, `X-Studio-ID: studio-clay` и `X-Guest-ID: guest-pair`.
2. В кабинете отмените пятничные записи по очереди. После первой отмены свободно одно место. После второй в чате появится предложение на двоих за 5 000 ₽ с предоплатой 1 000 ₽. Срок ответа — пять минут, максимум до начала занятия.
3. До принятия предложения вызовите в Swagger `search_alternatives` с полученным `offer_id` и субботним окном из примера. В деморасписании суббота стоит 5 400 ₽ за двоих. Поиск сохраняет пятницу до исходного срока. Для выбора субботы передайте полученный вариант в `switch_offer`.
4. Нажмите «Забронировать» на действующей карточке. Checkout создаёт бронь в состоянии `AWAITING_PAYMENT`, в расписании оба места заняты. Повтор принятия возвращает тот же `booking_id`.

Для гостевых маршрутов в Swagger используйте `Session` со значением `local-guest`, для кабинета — `local-studio`. Даты демонабора — 11 и 12 декабря 2026 года. Интеграционные тесты подготавливают будущие занятия относительно даты запуска. Команда `make demo-offer` отдельно доставляет статический пример карточки для разработки интерфейса. При настроенной LLM заявку можно также создать в чате.

Для второго субботнего сценария в локальной демобазе установите цену 2 900 ₽ за место и повторите поиск по действующему пятничному предложению. За двоих Booking вернёт 5 800 ₽. Для возврата к первому сценарию установите `price_per_seat = 270000`.

```sh
docker compose exec -T db psql -U booking_dev -d freeslot -c "UPDATE booking.sessions SET price_per_seat = 290000 WHERE studio_id = 'studio-clay' AND id = 'ses-sat-01'"
```

## Подключить вторую студию

В Swagger откройте раздел «Подключение студии». Оператор создаёт точку через `PUT /internal/studios/{id}` и выдаёт администратору доступ к её кабинету. Администратор загружает [каталог с исходными записями](demo/onboarding_catalog.json) через `PUT /studio/onboarding` и приглашает гостей через `POST /studio/guest-sessions`. Часовой пояс и платёжный профиль задаются для каждой точки отдельно. [Роли, форматы и ссылки для входа](docs/api.md#подключение-бизнеса).

На отдельном запущенном стеке выполните `make smoke-onboarding`. Проверка создаёт две тестовые студии, выдаёт гостевые сессии, отменяет записи, проверяет доставку предложения в нужный чат и принимает бронь.
Checkout записывает согласие, бронь и событие в одной транзакции с резервом. При настроенном `YOOKASSA_MCP_TOKEN` в локальном `.env` Agent планирует выпуск счёта по `CheckoutAuthorized`, а Booking worker создаёт счёт и сверяет его статус через MCP ЮKassa. Профиль привязан к `YOOKASSA_STUDIO_ID`, по умолчанию `studio-clay`. При нативном запуске передайте переменные среды процессам Booking и Booking worker.

## Где продолжать каждому участнику

| Участник | Точки входа | Первая самостоятельная задача |
|---|---|---|
| 1 · Inventory, серверный онбординг и сборка Booking | [Inventory](internal/booking/inventory/), [сборка](cmd/booking/main.go), [запись в outbox](internal/booking/platform/outbox.go), [доставка](internal/booking/worker/), [миграции](migrations/inventory/) | Проверить [подбор и резервы на PostgreSQL](internal/booking/inventory/postgres_test.go) и пройти пятничный сценарий с Agent и Checkout. |
| 2 · Agent и гостевой чат | [Agent](internal/agent/), [чат React](web/src/features/chat/), [миграции](migrations/agent/) | Подключить ход LLM к принятой реплике, сохранить ответ и проверить выбор действия на двух [субботних фикстурах](demo/fixtures/). |
| 3 · Checkout и платежи | [Checkout](internal/booking/checkout/), [карточка React](web/src/features/checkout/), [миграции](migrations/checkout/) | Использовать тест принятия с подменой InventoryPort для разработки платежей. Подключить выпуск и проверку счёта через платёжный адаптер. |
| 4 · Кабинет и демо | [Studio API](internal/booking/studio/), [кабинет React](web/src/features/studio/), [демоданные и smoke](demo/) | Подключить экран онбординга к API участника 1, расширить расписание и отчёт. Кабинет уже использует интерфейсы чтения Inventory и Checkout. |

Два API имеют отдельные процессы. Inventory, Checkout и Studio регистрируют обработчики внутри Booking. Новый маршрут добавляйте в соответствующий модуль. Общую форму ответа сначала меняйте в [OpenAPI](api/openapi.json).

**Как работать с подменами.** В [Booking](cmd/booking/main.go) конструктор `checkout.New(db, inventory)` получает реализацию InventoryPort. [Тест Checkout](internal/booking/checkout/accept_test.go) подставляет свой Inventory и проверяет успешный commit и откат при ошибке. В [Agent](cmd/agent/main.go) регистрация принимает [BookingTools](internal/agent/booking.go). Участник 2 может передать свою реализацию с ответами для нужного сценария. Рабочий HTTP-клиент использует `BOOKING_URL` и `SERVICE_TOKEN`. Команда чата `/offers` вызывает чтение контекста гостя. [Тест Agent](internal/agent/booking_test.go) показывает, как получить карточку из подмены. Оба примера запускаются без соседних сервисов и БД.

```sh
go test ./internal/booking/checkout ./internal/agent
```

## Разработка отдельных частей

Для запуска инструментов на хосте нужны Go 1.24+, Node.js 22.12+ и npm. `make` сокращает команды из [Makefile](Makefile). Python 3 используется только для HTTP smoke-теста.

**Только фронтенд.** Поднимите серверы с БД и запустите Vite с горячей перезагрузкой.

```sh
docker compose up --build -d --wait booking agent booking-worker
npm --prefix web ci
make web
```

Vite направляет `/api/guest/messages` и `/api/internal/events` в Agent, остальные `/api/*` — в Booking. Префикс снимается перед отправкой. Для других адресов задайте переменные `AGENT_URL` и `BOOKING_URL` при запуске Vite. В полном Compose изменения в `web/src/` также видны сразу.

**Go-сервисы на хосте.** Из остановленного стека поднимите одну БД и примените миграции.

```sh
make db
make migrate
```

В отдельных терминалах запускайте `make booking`, `make agent` и `make worker` по мере необходимости. Значения по умолчанию подходят для Compose-БД на порту 55432. Для другой БД задайте `BOOKING_DATABASE_URL` и `AGENT_DATABASE_URL`. Адреса HTTP-серверов меняются через `BOOKING_ADDR` и `AGENT_ADDR`, адрес Agent для воркера — через `AGENT_URL`. Для демонстрации outbox с нативным Booking выполните `go run ./cmd/demo-offer < demo/fixtures/events.json`.

**Миграции.** Добавьте следующий SQL-файл вида `002_название.sql` в каталог своего модуля и выполните `make migrate` либо `docker compose up --build migrate`. Журнал учитывает модуль и имя файла. Каждая миграция и её отметка применяются в одной транзакции. Подготовленные демоданные обновляйте новым номером в `demo/`.

## Контракты и проверки

[api/openapi.json](api/openapi.json) — общий источник для Swagger, типов клиента и схемы проверки событий. После изменения контракта выполните команды ниже и включите обновлённый [schema.d.ts](web/src/api/schema.d.ts) в то же изменение.

```sh
npm --prefix web ci
make generate
make test
make build
```

Для интеграционных тестов Inventory и Checkout задайте `BOOKING_TEST_DATABASE_URL` с адресом отдельной мигрированной PostgreSQL без работающего воркера.

`make test` проверяет Go-модуль приложения, запускает `go vet` и выявляет расхождения с типами фронтенда. `make build` собирает Go-программы, проверяет TypeScript и упаковывает React и Swagger. Для работающего стека `make smoke` проверяет маршруты через Vite, разграничение ролей, историю, повторную отправку и кабинет. Smoke добавляет одну тестовую реплику. Адрес переопределяется через `WEB_URL`.

[Архитектура и зоны ответственности](docs/architecture.md) · [Схемы взаимодействия фронтенда и бэкенда](docs/frontend-backend.md) · [Описание контрактов и фикстур](docs/api.md)
