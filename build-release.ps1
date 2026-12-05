# ساخت نسخه‌ی ریلیز آوند (ویندوز).  اجرا:  .\build-release.ps1 -Version 1.1.0
# پیش‌نیاز: Go 1.24+ و فایل avand-keys.txt (خروجی `avand.exe keygen`) کنار این اسکریپت؛ آن فایل هرگز در گیت نمی‌رود.
param([Parameter(Mandatory = $true)][string]$Version)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$Repo = 'voidlessorg/avand'
$Version = $Version.TrimStart('v')
$Tag = "v$Version"

$keys = Get-Content .\avand-keys.txt -Raw
$pub = [regex]::Match($keys, 'PUBLIC[^\r\n]*?([0-9a-f]{64})\b').Groups[1].Value
$priv = [regex]::Match($keys, 'PRIVATE[^\r\n]*?([0-9a-f]{128})\b').Groups[1].Value
if (-not $pub -or -not $priv) { throw 'avand-keys.txt خوانده نشد (کلید عمومی/خصوصی پیدا نشد).' }

Write-Host '== تست‌ها' -ForegroundColor Cyan
go vet ./...; if ($LASTEXITCODE) { throw 'go vet failed' }
go test ./...; if ($LASTEXITCODE) { throw 'go test failed' }

if (Test-Path dist) { Remove-Item dist -Recurse -Force }
New-Item dist -ItemType Directory | Out-Null
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'

Write-Host "== ساخت avand-windows-amd64.exe ($Tag)" -ForegroundColor Cyan
$ld = "-s -w -H windowsgui -X main.Version=$Version -X main.UpdateRepo=$Repo -X main.UpdatePubKey=$pub"
go build -trimpath -ldflags $ld -o dist\avand-windows-amd64.exe .
if ($LASTEXITCODE) { throw 'build failed' }

Write-Host '== امضا (ed25519) — باید دقیقاً با تگ ریلیز یکی باشد' -ForegroundColor Cyan
& .\dist\avand-windows-amd64.exe sign (Resolve-Path .\dist\avand-windows-amd64.exe).Path $Tag $priv
Start-Sleep -Milliseconds 500
if (-not (Test-Path .\dist\avand-windows-amd64.exe.sig)) { throw 'فایل .sig ساخته نشد' }

Write-Host '== ساخت نصاب Avand-Setup.exe' -ForegroundColor Cyan
Copy-Item .\dist\avand-windows-amd64.exe .\installer\avand.exe -Force
Push-Location installer
try {
    go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$Version" -o ..\dist\Avand-Setup.exe .
    if ($LASTEXITCODE) { throw 'installer build failed' }
} finally { Pop-Location; Remove-Item .\installer\avand.exe -Force -ErrorAction SilentlyContinue }

Write-Host "`nآماده شد در پوشه‌ی dist:" -ForegroundColor Green
Get-ChildItem dist | ForEach-Object { '{0,-34} {1,8:N1} MB' -f $_.Name, ($_.Length / 1MB) }
Write-Host "`nمرحله‌ی بعد: ریلیز $Tag را در گیت‌هاب بسازید (راهنما: RELEASE.md)" -ForegroundColor Yellow
