# Взаимодействие фронтенда и бэкенда

Схемы описывают целевой сценарий приложения. Реализованные маршруты и точки входа для каждого участника перечислены в [README шаблона](../README.md).

Гостевой чат читает переписку из Agent. Карточка брони и кабинет студии обращаются к Booking. Все вызовы из браузера используют `Authorization: Bearer <session>`. Для `/guest/*` нужна сессия гостя, для `/studio/*` — администратора студии. Маршруты `/internal/*` вызывают серверные компоненты со служебной авторизацией. Форматы запросов, ответов и примеры ошибок приведены в [OpenAPI](../api/openapi.json).

## Чат и предложение

```mermaid
sequenceDiagram
    participant Chat as Чат гостя
    participant Agent
    participant Booking
    Chat->>Agent: POST /guest/messages (message_id, text)
    Agent-->>Chat: 200 с message_id
    Agent->>Booking: POST /internal/wait-requests после уточнения условий
    Booking-->>Agent: 200 с заявкой в очереди
    Booking->>Agent: POST /internal/events (OfferReady) после подбора
    Agent-->>Booking: 200 после записи в inbox
    Chat->>Agent: GET /guest/messages
    Agent-->>Chat: 200 с messages и next_cursor
    Chat->>Agent: GET /guest/messages?after=cursor
    Agent-->>Chat: 200 с новыми сообщениями или пустым списком
```

Чат передаёт непустой `next_cursor` как `after` при следующем чтении. При повторном открытии без локальной истории он начинает без `after`. Поле `role` у текстовой реплики различает гостя и Agent, а `message_id` связывает отправленную реплику с записью в истории. Повторная доставка `event_id` даёт одну карточку.

Если гость просит проверить субботу, Agent вызывает `POST /internal/tools/search_alternatives`. При цене 5 400 ₽ за двоих он спрашивает, менять ли дату. После выбора гостя `POST /internal/tools/switch_offer` повторно проверяет места и цену и возвращает новую `Quote`. При цене 5 800 ₽ и лимите 5 500 ₽ Agent сохраняет исходную пятницу до её дедлайна. Для явного отказа от оффера чат вызывает Booking через `POST /guest/offers/{id}/decline` с `command_id` и `expected_version`.

## Согласие и ссылка на оплату

```mermaid
sequenceDiagram
    participant Card as Карточка гостя
    participant Booking
    participant Agent
    Card->>Booking: POST /guest/offers/{id}/accept (command_id, expected_version)
    alt Резерв создан
        Booking-->>Card: 200 BookingStatus с booking_id и AWAITING_PAYMENT
        Booking->>Agent: POST /internal/events (CheckoutAuthorized) после commit
        Agent->>Booking: POST /internal/tools/issue_deposit_invoice
        Booking-->>Agent: 200 Invoice
        Booking->>Agent: POST /internal/events (InvoiceReady) после сохранения счёта
        Card->>Booking: GET /guest/bookings/{id}
        Booking-->>Card: 200 BookingStatus с актуальным invoice
    else Оффер истёк, изменился или мест уже нет
        Booking-->>Card: 409 Error с причиной отказа
    end
```

Карточка показывает дату, места, полную цену и сумму предоплаты из `Quote`. По нажатию она передаёт ID оффера в пути и его показанную версию в теле. Суммы в контракте указаны в копейках за всю группу. При потере ответа карточка повторяет запрос с прежним `command_id` и телом. Изменение параметров с тем же ключом возвращает `409 command_conflict`. При `stale_version` нужно показать актуальные условия и снова получить согласие.

## Статус после оплаты или перезагрузки

```mermaid
sequenceDiagram
    participant Chat as Чат и карточка
    participant Agent
    participant Booking
    Chat->>Agent: GET /guest/messages
    Agent-->>Chat: 200 с историей и booking_id в сообщении о брони
    Chat->>Booking: GET /guest/bookings/{id}
    Booking-->>Chat: 200 BookingStatus
    Chat->>Agent: POST /guest/messages с вопросом об оплате
    Agent-->>Chat: 200 с message_id
    Agent->>Booking: POST /internal/tools/check_deposit_invoice (booking_id)
    Booking-->>Agent: 200 Invoice с результатом проверки
    Booking->>Agent: POST /internal/events (BookingConfirmed) при подтверждении
    Chat->>Agent: GET /guest/messages?after=cursor
    Agent-->>Chat: 200 с сообщением о подтверждении и booking_id
    Chat->>Booking: GET /guest/bookings/{id}
    Booking-->>Chat: 200 BookingStatus со статусом CONFIRMED
```

После обработки `CheckoutAuthorized` Agent добавляет в историю текстовое сообщение с `role: "agent"` и `booking_id`. Это позволяет восстановить карточку, пока счёт ещё готовится. Переход гостя по ссылке открывает платёжную страницу. Подтверждение приходит после проверки платежа в Booking, в том числе при фоновой сверке.

| Состояние из GET брони | Что показывает карточка |
|---|---|
| `AWAITING_PAYMENT`, счёта пока нет или он `ISSUING` | Резерв создан, готовится счёт |
| `AWAITING_PAYMENT`, счёт `PENDING` | Кнопку оплаты на сумму `invoice.amount_minor`, если есть `invoice.url` |
| `AWAITING_PAYMENT`, счёт `REVIEW` | Идёт проверка, резерв сохраняется |
| `CONFIRMED` | Бронь подтверждена |
| `CANCELED` | Бронь отменена |

## Кабинет студии

```mermaid
sequenceDiagram
    participant Studio as Кабинет студии
    participant Booking
    Studio->>Booking: GET /studio/schedule
    Booking-->>Studio: 200 с sessions, free_seats и bookings
    Studio->>Booking: POST /studio/bookings/{id}/cancel (command_id)
    Booking-->>Studio: 200 с ok
    Studio->>Booking: GET /studio/schedule
    Booking-->>Studio: 200 с обновлённым расписанием
    Studio->>Booking: GET /studio/results
    Booking-->>Studio: 200 с местами, бронями, стоимостью и предоплатой
```

В путь отмены кабинет подставляет `booking_id` исходной записи из расписания. Для второй записи нужен отдельный `command_id`. В пятничном сценарии первая отмена освобождает одно место. После второй администратор выставляет оба места через `POST /studio/sessions/{id}/quota`, и их можно предложить паре. После подтверждения её брони в отчёте будет 2 повторно занятых места, 1 бронь, 5 000 ₽ стоимости и 1 000 ₽ полученной предоплаты.
