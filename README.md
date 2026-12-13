# Auction

Интернет-аукцион, вариант 43.

Серверная часть находится в [backend](backend/README.md): Go `net/http`, PostgreSQL, Redis, RabbitMQ, MinIO и Swagger UI.

## Локальный запуск

```powershell
cd backend
Copy-Item .env.example .env
docker compose up --build --remove-orphans -d
```

Swagger UI: http://localhost:8080/swagger/

Документация API: [backend/docs/API.md](backend/docs/API.md).
