# One-shot release: test -> build -> sign -> installer -> git commit/push -> GitHub release
# Usage:  .\release.ps1 -Version 1.1.0 [-Notes "text"] [-SkipPush] [-Draft]
param(
    [string]$Version,
    [string]$Notes,
    [switch]$SkipPush,
    [switch]$Draft
)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$Repo = 'voidlessorg/avand'

function Need($cmd, $hint) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) { throw "$cmd پیدا نشد. $hint" }
}
Need go  'Go را نصب کنید: https://go.dev/dl/'
Need git 'Git را نصب کنید: winget install Git.Git'
Need gh  'GitHub CLI را نصب کنید: winget install GitHub.cli   (بعد یک‌بار: gh auth login)'

if (-not (Test-Path .\avand-keys.txt)) {
    throw 'فایل avand-keys.txt کنار اسکریپت نیست. همان کلید قبلی را بگذارید؛ کلید جدید نسازید، وگرنه نسخه‌های نصب‌شده آپدیت را قبول نمی‌کنند.'
}
gh auth status 2>&1 | Out-Null
if ($LASTEXITCODE) { throw 'وارد GitHub نشده‌اید. اجرا کنید: gh auth login' }

if (-not $Version) { $Version = Read-Host 'شماره‌ی نسخه (مثلاً 1.1.0)' }
$Version = $Version.Trim().TrimStart('v')
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw 'شماره‌ی نسخه باید مثل 1.1.0 باشد.' }
$Tag = "v$Version"

# نسخه باید از آخرین ریلیز بزرگ‌تر باشد
$last = (gh release view --repo $Repo --json tagName --jq .tagName 2>$null)
if ($last) {
    $a = [version]($last.TrimStart('v')); $b = [version]$Version
    if ($b -le $a) { throw "نسخه‌ی $Tag از آخرین ریلیز ($last) بزرگ‌تر نیست." }
}

Write-Host "`n=== بیلد و امضا ($Tag)" -ForegroundColor Cyan
& .\build-release.ps1 -Version $Version
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue

$files = @('dist\Avand-Setup.exe', 'dist\avand-windows-amd64.exe', 'dist\avand-windows-amd64.exe.sig')
foreach ($f in $files) { if (-not (Test-Path $f)) { throw "فایل $f ساخته نشده." } }

if (-not $SkipPush) {
    Write-Host "`n=== گیت: کامیت و پوش" -ForegroundColor Cyan
    if (-not (Test-Path .git)) {
        git init -b main | Out-Null
        git remote add origin "https://github.com/$Repo.git"
        git fetch origin
        git reset origin/main | Out-Null   # فقط تاریخچه را بگیر، فایل‌های محلی را دست نزن
    }
    git add -A
    git diff --cached --quiet
    if ($LASTEXITCODE) { git commit -m "Release $Tag" }
    git push origin HEAD:main
    if ($LASTEXITCODE) { throw 'git push ناموفق بود. اگر شاخه‌ی main تغییر کرده، اول git pull --rebase origin main بزنید.' }
}

Write-Host "`n=== ساخت ریلیز گیت‌هاب" -ForegroundColor Cyan
if (-not $Notes) { $Notes = "Avand $Version" }
$nf = Join-Path $env:TEMP "avand-notes-$Version.txt"
[IO.File]::WriteAllText($nf, $Notes, (New-Object Text.UTF8Encoding($false)))
$args2 = @('release', 'create', $Tag) + $files + @('--repo', $Repo, '--target', 'main', '--title', "Avand $Version", '--notes-file', $nf)
if ($Draft) { $args2 += '--draft' } else { $args2 += '--latest' }
gh @args2
if ($LASTEXITCODE) { throw 'ساخت ریلیز ناموفق بود.' }
Remove-Item $nf -ErrorAction SilentlyContinue

Write-Host "`nتمام شد ✔  https://github.com/$Repo/releases/tag/$Tag" -ForegroundColor Green
