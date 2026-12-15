# Auction

Интернет-аукцион, вариант 43.

[Frontend](frontend/) — React, TypeScript и Vite. Веб-интерфейс включает каталог, торги в реальном времени и личный кабинет покупателя и продавца.

Серверная часть находится в [backend](backend/README.md): Go `net/http`, PostgreSQL, Redis, RabbitMQ, MinIO и Swagger UI.

## Запуск всего приложения

Из корня `auction/` при запущенном Docker Desktop выполните команду.

```powershell
docker compose up
```

[Аукцион](http://localhost:8080/) · [Swagger UI](http://localhost:8080/swagger/) · [Документация API](backend/docs/API.md)

Compose использует настройки разработки из `backend/.env.example`. Свои значения можно задать в `.env` в корне `auction/`. Для фонового запуска используйте `docker compose up -d`.

Проверка прав PostgreSQL и обновление существующего тома описаны в [инструкции администратора БД](backend/docs/DATABASE.md).

<details>
<summary>Отдельный запуск Backend</summary>

```powershell
cd backend
if (!(Test-Path .env)) { Copy-Item .env.example .env }
docker compose up --build --remove-orphans -d
```

Инструкции по обслуживанию и тестированию находятся в [документации Backend](backend/README.md).

</details>
