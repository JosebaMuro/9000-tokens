# Instala el MSI en silencio, comprueba programa, accesos directos y PATH,
# y lo desinstala comprobando que no queda nada.
# Uso: pwsh scripts/msi-test.ps1 dist\infinito-win-x64.msi
param([Parameter(Mandatory = $true)][string]$Msi)
$ErrorActionPreference = 'Stop'
$Msi = (Resolve-Path $Msi).Path
$log = Join-Path $env:RUNNER_TEMP 'msi'
New-Item -ItemType Directory -Force $log | Out-Null
$dir = Join-Path $env:ProgramFiles 'Infinito'
$exe = Join-Path $dir 'infinito.exe'
$menu = Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs\Infinito'
$desk = Join-Path $env:PUBLIC 'Desktop\Infinito.lnk'
function Fallo($m) { Write-Host "FALLO: $m"; exit 1 }
function Msiexec($a, $l) {
  $p = Start-Process msiexec.exe -ArgumentList $a -Wait -PassThru
  if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
    Get-Content $l -Tail 60 -ErrorAction SilentlyContinue
    Fallo "msiexec $a terminó con $($p.ExitCode)"
  }
}

Write-Host "== Instalar"
Msiexec "/i `"$Msi`" /qn /norestart /l*v `"$log\install.log`"" "$log\install.log"
if (-not (Test-Path $exe)) { Fallo "no está $exe" }
& $exe version
if ($LASTEXITCODE -ne 0) { Fallo "infinito.exe version terminó con $LASTEXITCODE" }
foreach ($s in 'Infinito.lnk', 'Infinito (GUI).lnk', 'Infinito (TUI).lnk', 'Infinito Avatares.lnk') {
  if (-not (Test-Path (Join-Path $menu $s))) { Fallo "falta el acceso del menú Inicio $s" }
}
if (-not (Test-Path $desk)) { Fallo "falta el acceso del escritorio" }
$sh = (New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path $menu 'Infinito (GUI).lnk'))
Write-Host "Acceso GUI: $($sh.TargetPath) $($sh.Arguments)"
if ($sh.TargetPath -ne $exe -or $sh.Arguments -ne 'gui') { Fallo "el acceso GUI no apunta a '$exe gui'" }
$path = [Environment]::GetEnvironmentVariable('PATH', 'Machine')
if ($path -notlike "*$dir*") { Fallo "la carpeta de Infinito no está en el PATH del sistema" }
$app = Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*' |
  Where-Object { $_.DisplayName -eq 'Infinito' }
if (-not $app) { Fallo "no aparece en Aplicaciones instaladas" }
Write-Host "Instalado: $($app.DisplayName) $($app.DisplayVersion) ($($app.Publisher))"

Write-Host "== Reinstalar encima (misma versión)"
Msiexec "/i `"$Msi`" /qn /norestart /l*v `"$log\reinstall.log`"" "$log\reinstall.log"
$n = @(Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*' |
  Where-Object { $_.DisplayName -eq 'Infinito' }).Count
if ($n -ne 1) { Fallo "hay $n Infinito instalados (debería sustituir al anterior)" }

Write-Host "== Desinstalar"
Msiexec "/x `"$Msi`" /qn /norestart /l*v `"$log\uninstall.log`"" "$log\uninstall.log"
if (Test-Path $exe) { Fallo "sigue estando $exe" }
if (Test-Path $menu) { Fallo "sigue estando la carpeta del menú Inicio" }
if (Test-Path $desk) { Fallo "sigue estando el acceso del escritorio" }
$path = [Environment]::GetEnvironmentVariable('PATH', 'Machine')
if ($path -like "*$dir*") { Fallo "la carpeta de Infinito sigue en el PATH" }
Write-Host "OK: el MSI instala, se actualiza y se desinstala bien"
