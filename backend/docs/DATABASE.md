# PostgreSQL интернет-аукциона

## Установка на Windows

1. Установите [Git for Windows](https://git-scm.com/install/windows) и [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/). В Docker Desktop выберите движок WSL 2 и Linux-контейнеры. Если Windows сообщает об отсутствии WSL, выполните `wsl --install` и перезагрузите компьютер. PostgreSQL, psql и Flyway запускаются в контейнерах.
2. Откройте Docker Desktop. В PowerShell проверьте `git --version`, `docker info` и `docker compose version`.
3. Клонируйте общий репозиторий и перейдите в его корень.

```powershell
git clone https://github.com/radeflex/auction.git
cd auction
```

Для нового локального стенда скопируйте шаблон настроек, если своего файла ещё нет.

```powershell
if (!(Test-Path .env)) { Copy-Item backend/.env.example .env }
notepad .env
```

Укажите разные значения `POSTGRES_PASSWORD` для администратора и `POSTGRES_APP_PASSWORD` для приложения. Подойдут длинные случайные строки из букв и цифр, поскольку приложение подставляет пароль в URI. Для учебного запуска можно использовать значения из шаблона. Действующие пароли храните в локальном `.env`, который исключён из Git.

## Запуск и проверка

Все команды выполняются из корня репозитория.

```powershell
docker compose config --quiet
docker compose up -d --build
docker compose ps -a
docker compose logs configure-db migrate
docker compose run --rm --no-deps db-check
Invoke-RestMethod http://localhost:8080/health/ready
Invoke-RestMethod http://localhost:8080/api/topics
```

Откройте <http://localhost:8080/>. Сервисы `configure-db` и `migrate` должны завершиться с кодом 0. Проверка `db-check` завершается строкой `PASS: PostgreSQL roles, migrations, data access, and connection restrictions`. Она проверяет SQL-доступ из сети Compose и откатывает пробные изменения таблиц. Как и обычные вставки PostgreSQL, такая проверка может увеличить значение счётчика идентификаторов.

Для проверки сценария ставок, автоставок и тестового залога можно дополнительно установить [PowerShell 7](https://learn.microsoft.com/powershell/scripting/install/install-powershell-on-windows) и выполнить `pwsh -File backend/scripts/smoke.ps1`. Скрипт создаёт демонстрационные учётные записи и лот в текущей БД.

## Действующий том

Сохраните текущее значение `POSTGRES_PASSWORD`, под которым том был инициализирован. Менять пароль администратора в `.env` отдельно от команды PostgreSQL нельзя: он уже хранится в кластере. Добавьте отдельный `POSTGRES_APP_PASSWORD` в тот `.env`, с которым запускаете проект. Для корневого Compose это корневой `.env`, для самостоятельного запуска сервера это `backend/.env`. Используйте то же имя проекта Compose, с которым создавали том.

Перед обновлением сделайте резервную копию. Из корня работающего проекта:

```powershell
pwsh -File backend/scripts/backup.ps1 -Destination ./backend/backups
```

Получите изменения в свой checkout и выполните `docker compose up -d --build`. PostgreSQL перечитает правила доступа после пересоздания контейнера с прежним томом. `configure-db` синхронизирует роль приложения с новым паролем, а Flyway проверит применённые миграции. Запустите проверку доступа и откройте каталог. Для остановки с сохранением данных используйте `docker compose stop`.

## Роли и конфигурация

| Компонент | Права и назначение |
|---|---|
| `auction` | Владелец базы, администрирование кластера, Flyway и резервирование. |
| `auction_app` | API и worker. Вход в `auction`, чтение, добавление и обновление прикладных данных и доступ к последовательностям. Удаление предусмотрено только в `photos` и `topic_subscriptions`. |
| Остальные логины | Отклоняются правилами `pg_hba.conf`. Право `CONNECT` для `PUBLIC` в БД `auction` отозвано. |

`db/admin/pg_hba.conf` задаёт допуск к серверу. PostgreSQL выбирает первое совпавшее правило. `db/admin/configure.sql` настраивает роль и права подключения, а `db/migrations/V3__runtime_privileges.sql` выдаёт прикладные права на объекты схемы. Миграция V4 закрывает прикладной роли доступ к журналу Flyway. PostgreSQL слушает внутреннюю сеть Compose. Сайт публикуется на `http://localhost:8080/`.

Для просмотра параметров и схемы от администратора:

```powershell
docker compose exec postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" psql -U auction -d auction'
```

В psql выполните `\conninfo`, `\du`, `\dt`, `\dp public.topics`, `SHOW hba_file;` или `SELECT * FROM pg_hba_file_rules;`. Команда `\q` завершает сеанс.
