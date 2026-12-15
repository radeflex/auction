param([Parameter(Mandatory=$true)][string]$Backup)
$ErrorActionPreference = 'Stop'
$backupFile = (Resolve-Path -LiteralPath $Backup).Path
$containerId = docker compose ps -q postgres
if (-not $containerId) { throw 'PostgreSQL container is not running' }
docker cp $backupFile "${containerId}:/tmp/auction-restore.dump"
if ($LASTEXITCODE -ne 0) { throw 'docker cp failed' }
docker compose exec -T postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" pg_restore -U auction -d auction --clean --if-exists --no-owner /tmp/auction-restore.dump'
if ($LASTEXITCODE -ne 0) { throw 'pg_restore failed' }
