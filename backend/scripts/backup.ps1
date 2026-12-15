param([string]$Destination = './backups')
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force -Path $Destination | Out-Null
$backupFile = Join-Path (Resolve-Path $Destination) ('auction-' + (Get-Date -Format yyyyMMdd-HHmmss) + '.dump')
# PowerShell redirection may corrupt native binary output. Copy the completed file instead.
docker compose exec -T postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" pg_dump -U auction -d auction -Fc -f /tmp/auction-backup.dump'
if ($LASTEXITCODE -ne 0) { throw 'pg_dump failed' }
$containerId = docker compose ps -q postgres
docker cp "${containerId}:/tmp/auction-backup.dump" $backupFile
if ($LASTEXITCODE -ne 0) { throw 'docker cp failed' }
Write-Output $backupFile
