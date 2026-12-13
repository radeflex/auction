# Подключение веб-клиента

Интерактивная документация Swagger UI: `http://localhost:8080/swagger/`. В ней можно выполнять запросы кнопкой `Try it out`. Войдите через `POST /api/auth/login` внутри UI: cookie и CSRF будут использоваться автоматически. Альтернатива — `Authorize` → `SessionBearer`, вставьте токен сессии без префикса `Bearer`. После обновления страницы вход в UI нужно повторить. Статические файлы Swagger UI поставляются с проектом и встроены в сервер.

Базовый адрес локального стенда: `http://localhost:8080`. Контракт: [OpenAPI](../api/openapi.json), также `GET /openapi.json`. Все суммы — целые копейки RUB, например `1500050` = 15 000,50 ₽. Даты — RFC3339 с часовым поясом, сервер возвращает UTC. Предельная сумма — `1000000000000` копеек. `limit` по умолчанию 50, максимум 100; `offset` — смещение.

## Вход и сессия

`POST /api/auth/register`: `{"login":"buyer01","email":"buyer@example.test","password":"My-password-123!"}`.

`POST /api/auth/login`: `{"login":"buyer01","password":"My-password-123!"}`.

Ответ: `{ "user": {...}, "token": "...", "csrf_token": "...", "expires_in": 86400 }`. Одновременно сервер устанавливает HttpOnly-cookie `auction_session` с SameSite=Lax. У обычных пользователей одна роль `USER`: они могут покупать и продавать. `ADMIN` дополнительно создаёт тематики, блокирует пользователей и видит все залоги.

Для React используйте cookie и храните CSRF-токен в памяти:

```typescript
const BASE = 'http://localhost:8080';
let csrf = '';

export async function login(login: string, password: string) {
  const res = await fetch(`${BASE}/api/auth/login`, {
    method: 'POST', credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ login, password }),
  });
  const result = await res.json();
  if (!res.ok) throw new Error(result.error.message);
  csrf = result.csrf_token;
  return result.user;
}

export async function placeBid(id: number, amount: number) {
  const res = await fetch(`${BASE}/api/auctions/${id}/bids`, {
    method: 'POST', credentials: 'include',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
    body: JSON.stringify({ amount }),
  });
  const result = await res.json();
  if (!res.ok) throw new Error(result.error.message);
  return result;
}
```

Для CLI и интеграций можно передавать `Authorization: Bearer <token>` без CSRF-заголовка. Это непрозрачный токен сессии Redis. Выход — `POST /api/auth/logout`; он удаляет текущую сессию. При смене пароля через `PATCH /api/users/me` нужны `password` и `current_password`.

Для отдельного React dev-сервера задайте `ALLOWED_ORIGIN=http://localhost:5173` в окружении API или `.env`. `PUBLIC_URL` оставьте адресом API: `http://localhost:8080`. Origin самого API также разрешён, поэтому вход и запросы Swagger работают параллельно с клиентом. В локальном HTTP-стенде используется `COOKIE_SECURE=false`; для HTTPS-развёртывания включите его. Пара `localhost` на клиенте и API должна совпадать: не смешивайте `localhost` и `127.0.0.1` при cookie-аутентификации.

## Основной сценарий

1. Получить `GET /api/topics`. Создать черновик `POST /api/lots`: `{"topic_id":1,"title":"Чаша","description":"Чаша XX века"}`.
2. При необходимости загрузить фото: `POST /api/lots/{id}/photos`, multipart-поля `file`, `is_main`, `position`. Запрос максимум 8 MiB, JPEG/PNG/WebP. `PUT .../photos/{photoId}` заменяет файл; `DELETE` удаляет. Первое фото автоматически главное; удаление главного назначает следующее.
3. Опубликовать `POST /api/lots/{id}/auctions` с `start_price`, `min_step`, `deposit_amount`, `starts_at`, `ends_at`. Например, `10000`, `1000`, `1000`, будущие даты. Аукцион стартует по серверному времени.
4. Покупатель вызывает `POST /api/auctions/{id}/participations`. Ответ содержит `participation_id`, `deposit_id`, объект `payment`. Повторный запрос возвращает тот же залог и платёж. Подписка на лот создаётся автоматически.
5. В `mock` выполнить авторизованный `POST /api/dev/payments/{payment.id}/confirm`. В `http` открыть `payment.payment_url` на стороне провайдера; статус подтвердит подписанный webhook. Статус `PAID` у залога даёт доступ к ставкам.
6. Ручная ставка: `POST /api/auctions/{id}/bids` с `{"amount":10000}`. Автоставка: однократный `PUT /api/auctions/{id}/autobid` с `{"initial_amount":10000,"max_amount":20000}`. Собственную настройку можно прочитать через `GET` того же URL. Чужие лимиты не возвращаются.
7. Получать состояние и историю из `GET /api/auctions/{id}`. В нём есть `server_time`, `ends_at`, `current_price`, `leader_id`, `bids`. Новая допустимая ставка в последние две минуты добавляет ровно две минуты к текущему `ends_at`; правило повторяется для каждой допустимой ставки, в том числе автоматической.
8. После завершения `GET /api/users/me/deals` покажет сделку победителю и продавцу. `POST /api/deals/{id}/payment` возвращает платёж полной стоимости лота. Залог возвращается отдельно и не вычитается из цены.
9. После оплаты покупатель задаёт `PUT /api/deals/{id}/address`: `{"address":"Санкт-Петербург, ..."}`. Продавец отмечает `PATCH /api/deals/{id}/shipment`: `{"status":"SHIPPED","tracking_number":"RU123"}`, затем при необходимости `{"status":"RECEIVED"}`.
10. Покупатель подтверждает фактическое получение: `POST /api/deals/{id}/close` с `{"review":"Получено"}` или `{}`. Это допустимо после отправки: запрос покупателя сам является подтверждением получения.

Залоги: `GET /api/users/me/deposits`. При завершении торгов проигравшие получают возврат; победитель получает возврат после оплаты. Срок оплаты по умолчанию 48 часов. При просрочке сделка и залог получают `FORFEITED`, лот — `UNSOLD`; его можно выставить заново. Возврат отражается как `REFUNDED` только после успешной обработки фоновой командой. Поздняя оплата сделки возвращается отдельной командой.

Лот и фотографии редактируются в черновике или до старта запланированного аукциона. Финансовая история не удаляется. Автоставка устанавливается один раз на участие. При конкуренции лимитов итоговая цена — второй лимит плюс шаг, не выше лимита победителя и не ниже его начальной ставки. Равные лимиты выбираются по более ранней настройке; если равная сумма уже записана как действующая ставка, она сохраняет приоритет. Промежуточные повышения сведены к итоговой автоматической ставке.

## Подписки и события

- `POST` / `DELETE /api/subscriptions/topics/{id}` — добавить или убрать тематику.
- `POST /api/subscriptions/lots/{id}` — подписаться на лот; `GET /api/subscriptions` — мои подписки.
- `GET /api/notifications` — уведомления; `PATCH /api/notifications/{id}` — отметить прочитанным.
- `GET /api/users/me/lots` — свои лоты, включая черновики.

WebSocket — обычный JSON поверх RFC6455, без STOMP:

```typescript
const ws = new WebSocket('ws://localhost:8080/ws/auctions/12');
ws.onmessage = ({ data }) => {
  const event = JSON.parse(data);
  // CONNECTED: получить актуальный снимок через REST.
  // Остальные: { event_id, kind, payload }.
  // При BID_PLACED или END_TIME_EXTENDED обновить карточку/таймер.
};
```

`/ws/auctions/{id}` публичный. `/ws/notifications` требует cookie-сессию и отправляет `{type:"NOTIFICATION_CREATED",event_id,notification_id,title}`. Имена событий: `AUCTION_STARTED`, `BID_PLACED`, `END_TIME_EXTENDED`, `AUCTION_FINISHED`, `DEAL_PAID`, `DEAL_SHIPPED`, `DEAL_RECEIVED`, `DEAL_FORFEITED`. Первый кадр — `CONNECTED`, он не является изменением состояния.

После открытия соединения получите снимок через REST; события до получения снимка можно буферизовать. После разрыва переподключитесь и перечитайте состояние. Redis Pub/Sub не хранит пропущенные события. Outbox и очередь доставляют как минимум один раз: возможны повторения и перестановка событий между воркерами, поэтому учитывайте `event_id`, а итоговое состояние берите из REST. Приватные соединения перепроверяют сессию каждые 25 секунд.

## Платёжный адаптер

`PAYMENT_MODE=mock` полностью локален: реальных списаний, банковских возвратов и переводов нет. `/api/dev/payments/{id}/confirm` доступен только владельцу платежа и отсутствует в режиме `http`.

`PAYMENT_MODE=http` использует контракт адаптера, который нужно реализовать для конкретного банка:

| Запрос к адаптеру | Тело / ответ |
| --- | --- |
| `POST /payments` | `{payment_id,amount,currency,webhook_url}` → `{payment_url}` |
| `POST /payments/{id}/refund` | `{}` → 2xx после успешного возврата |
| `POST /payments/{id}/forfeit` | `{beneficiary_user_id}` → 2xx после перевода залога продавцу |

Каждый вызов содержит `Authorization: Bearer PAYMENT_API_TOKEN` и стабильный `Idempotency-Key`. Повторный запрос обязан возвращать прежний результат. Для возвратов ключ — `refund-<payment_id>`, для удержания — `forfeit-<payment_id>`. Если провайдер возвращает лишь «заявка принята», адаптер должен дождаться подтверждения перед ответом 2xx. При сбое команда останется в outbox и повторится с задержкой до 300 секунд.

Подтверждение оплаты: `POST /api/payments/webhook` с неизменённым JSON:

```json
{"event_id":"provider-event-1","payment_id":"...","type":"paid","amount":1000,"currency":"RUB"}
```

Заголовки: `X-Payment-Timestamp` — Unix seconds, `X-Payment-Signature` — hex HMAC-SHA256 от строки `<timestamp>.<raw JSON body>`, ключ `PAYMENT_WEBHOOK_SECRET`. Допустимое отклонение времени — пять минут. Проверяются сумма и валюта. Дубликат `event_id` не применяется повторно. `refunded` подтверждает только уже проведённый возврат и не инициирует произвольное изменение финансового состояния.

## Ошибки

Формат обработчиков API: `{"error":{"code":409,"message":"auction is not active"}}`. Коды: 400 — данные, 401 — сессия/подпись, 403 — права/CSRF, 404 — ресурс, 409 — состояние или дубликат, 415 — Content-Type, 429 — частота, 500 — внутренняя ошибка. Для JSON обязателен `Content-Type: application/json`; неизвестные поля отклоняются. Лимит приложения — 600 запросов в минуту с IP, для auth — 30; размер JSON ограничен 1 MiB, загрузки изображения — 8 MiB.
