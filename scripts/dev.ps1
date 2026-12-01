<#
.SYNOPSIS
  Run the backend and the web dev server together on Windows.

.DESCRIPTION
  Loads .env (created from .env.example if missing), builds the backend,
  starts it in the background, then runs the Vite dev server in this window.
  Ctrl+C stops both.

  Start the services first:  docker compose up -d --wait

.EXAMPLE
  ./scripts/dev.ps1
#>
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not (Test-Path .env)) {
  Copy-Item .env.example .env
  Write-Host 'created .env from .env.example'
}

# Load KEY=VALUE lines from .env into this process (comments and blanks skipped).
foreach ($line in Get-Content .env) {
  if ($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)\s*$') {
    [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim('"').Trim("'"), 'Process')
  }
}

if (-not (Test-Path web/node_modules)) {
  Push-Location web
  try { npm ci; if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' } } finally { Pop-Location }
}

Push-Location backend
try {
  # Idempotent: applies pending migrations and creates the dev app login.
  go run ./cmd/migrate up
  if ($LASTEXITCODE -ne 0) { throw 'database migration failed (is docker compose up?)' }
  # Demo tenants for the dev Keycloak users (alice, bob).
  go run ./cmd/migrate seed-dev
  if ($LASTEXITCODE -ne 0) { throw 'seeding dev tenants failed' }
  go build -o bin/api.exe ./cmd/api
  if ($LASTEXITCODE -ne 0) { throw 'backend build failed' }
} finally { Pop-Location }

$backend = Start-Process -FilePath (Join-Path $root 'backend/bin/api.exe') -NoNewWindow -PassThru
Write-Host "backend started (pid $($backend.Id)) on $env:HTTP_ADDR"

try {
  Push-Location web
  npm run dev
} finally {
  Pop-Location
  if (-not $backend.HasExited) {
    Stop-Process -Id $backend.Id -Force
    Write-Host 'backend stopped'
  }
}
