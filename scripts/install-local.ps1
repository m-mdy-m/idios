param(
    [string]$SourceDir = 'dist',
    [string]$InstallDir = '',
    [switch]$Uninstall,
    [string]$DesktopDirectory = '',
    [string]$ProgramsDirectory = '',
    [switch]$SkipPathUpdate
)
$ErrorActionPreference = 'Stop'
if (-not $InstallDir) {
    if ($env:IDIOS_INSTALL_DIR) { $InstallDir = $env:IDIOS_INSTALL_DIR }
    elseif ($env:LOCALAPPDATA) { $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\IDIOS' }
    else { throw 'LOCALAPPDATA is unavailable; pass -InstallDir explicitly.' }
}
$InstallDir = [System.IO.Path]::GetFullPath($InstallDir)
$DesktopDir = if ($DesktopDirectory) { [System.IO.Path]::GetFullPath($DesktopDirectory) } else { [Environment]::GetFolderPath('DesktopDirectory') }
$ProgramsDir = if ($ProgramsDirectory) { [System.IO.Path]::GetFullPath($ProgramsDirectory) } else { [Environment]::GetFolderPath('Programs') }

$CliPath = Join-Path $InstallDir 'idios.exe'
$DesktopAppPath = Join-Path $InstallDir 'idios-desktop.exe'
$Root = Split-Path -Parent $PSScriptRoot
$LauncherSource = Join-Path $Root 'packaging/windows/launch-idios.vbs'
$IconSource = Join-Path $Root 'clients/web/public/favicon.ico'
$LauncherPath = Join-Path $InstallDir 'launch-idios.vbs'
$IconPath = Join-Path $InstallDir 'idios.ico'
$PathMarker = Join-Path $InstallDir '.idios-path-added'

if ($Uninstall) {
    foreach ($process in (Get-CimInstance Win32_Process | Where-Object {
        ($_.Name -in @('idios.exe', 'idios-desktop.exe', 'idios-tui.exe')) -and
        $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase)
    })) {
        throw "Close $($process.Name) before uninstalling IDIOS."
    }

    Remove-Item -LiteralPath $CliPath, $DesktopAppPath, $LauncherPath, $IconPath, (Join-Path $InstallDir 'idios-tui.exe'), (Join-Path $InstallDir 'idios-tui-demo.exe') -Force -ErrorAction SilentlyContinue

    $Shell = New-Object -ComObject WScript.Shell
    $DesktopLink = Join-Path $DesktopDir 'IDIOS.lnk'
    $StartMenuLink = Join-Path (Join-Path $ProgramsDir 'IDIOS') 'IDIOS.lnk'
    foreach ($Link in @($DesktopLink, $StartMenuLink)) {
        if (Test-Path -LiteralPath $Link) {
            $Shortcut = $Shell.CreateShortcut($Link)
            if ($Shortcut.Arguments -like "*$LauncherPath*") {
                Remove-Item -LiteralPath $Link -Force
            }
        }
    }

    if (-not $SkipPathUpdate -and (Test-Path -LiteralPath $PathMarker)) {
        $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $Entries = @($UserPath -split ';' | Where-Object {
            $_ -and $_.TrimEnd('\') -ine $InstallDir.TrimEnd('\')
        })
        [Environment]::SetEnvironmentVariable('Path', ($Entries -join ';'), 'User')
        Remove-Item -LiteralPath $PathMarker -Force -ErrorAction SilentlyContinue
    }

    if (Test-Path -LiteralPath $InstallDir) {
        $remaining = Get-ChildItem -LiteralPath $InstallDir -Force -ErrorAction SilentlyContinue
        if (-not $remaining) { Remove-Item -LiteralPath $InstallDir -Force }
    }
    Write-Host "Uninstalled IDIOS from $InstallDir" -ForegroundColor Green
    exit 0
}

$SourceCli = Join-Path $SourceDir 'idios.exe'
$SourceDesktop = Join-Path $SourceDir 'idios-desktop.exe'
foreach ($source in @($SourceCli, $SourceDesktop, $LauncherSource, $IconSource)) {
    if (-not (Test-Path -LiteralPath $source -PathType Leaf)) {
        throw "Required installation file is missing: $source"
    }
}

if (Test-Path -LiteralPath $InstallDir) {
    $running = Get-CimInstance Win32_Process | Where-Object {
        ($_.Name -in @('idios.exe', 'idios-desktop.exe', 'idios-tui.exe')) -and
        $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase)
    }
    if ($running) {
        throw 'Close IDIOS before installing from a local build, then run make install again.'
    }
}
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# Each install has private staging/backup names, so an interrupted prior attempt
# cannot overwrite a recovery copy from another installation attempt.
$Transaction = [Guid]::NewGuid().ToString('N')
$CliStage = Join-Path $InstallDir ".idios.$Transaction.new.exe"
$DesktopStage = Join-Path $InstallDir ".idios-desktop.$Transaction.new.exe"
$LauncherStage = Join-Path $InstallDir ".launch-idios.$Transaction.new.vbs"
$IconStage = Join-Path $InstallDir ".idios.$Transaction.new.ico"
$CliBackup = Join-Path $InstallDir ".idios.$Transaction.backup.exe"
$DesktopBackup = Join-Path $InstallDir ".idios-desktop.$Transaction.backup.exe"
$LauncherBackup = Join-Path $InstallDir ".launch-idios.$Transaction.backup.vbs"
$IconBackup = Join-Path $InstallDir ".idios.$Transaction.backup.ico"

# Copy and validate all sources before moving any currently installed file.
Copy-Item -LiteralPath $SourceCli -Destination $CliStage
Copy-Item -LiteralPath $SourceDesktop -Destination $DesktopStage
Copy-Item -LiteralPath $LauncherSource -Destination $LauncherStage
Copy-Item -LiteralPath $IconSource -Destination $IconStage

$CliInstalled = $false
$DesktopInstalled = $false
$LauncherInstalled = $false
$IconInstalled = $false
try {
    if (Test-Path -LiteralPath $CliPath) { Move-Item -LiteralPath $CliPath -Destination $CliBackup }
    if (Test-Path -LiteralPath $DesktopAppPath) { Move-Item -LiteralPath $DesktopAppPath -Destination $DesktopBackup }
    if (Test-Path -LiteralPath $LauncherPath) { Move-Item -LiteralPath $LauncherPath -Destination $LauncherBackup }
    if (Test-Path -LiteralPath $IconPath) { Move-Item -LiteralPath $IconPath -Destination $IconBackup }

    Move-Item -LiteralPath $CliStage -Destination $CliPath
    $CliInstalled = $true
    Move-Item -LiteralPath $DesktopStage -Destination $DesktopAppPath
    $DesktopInstalled = $true
    Move-Item -LiteralPath $LauncherStage -Destination $LauncherPath
    $LauncherInstalled = $true
    Move-Item -LiteralPath $IconStage -Destination $IconPath
    $IconInstalled = $true

    foreach ($installed in @($CliPath, $DesktopAppPath, $LauncherPath, $IconPath)) {
        if (-not (Test-Path -LiteralPath $installed -PathType Leaf)) {
            throw "Installation did not produce expected file: $installed"
        }
    }
} catch {
    # Never remove a pre-existing destination unless its backup was created.
    # This preserves the old install even when a backup move itself fails.
    if ($CliInstalled -and (Test-Path -LiteralPath $CliPath)) { Remove-Item -LiteralPath $CliPath -Force }
    if ($DesktopInstalled -and (Test-Path -LiteralPath $DesktopAppPath)) { Remove-Item -LiteralPath $DesktopAppPath -Force }
    if ($LauncherInstalled -and (Test-Path -LiteralPath $LauncherPath)) { Remove-Item -LiteralPath $LauncherPath -Force }
    if ($IconInstalled -and (Test-Path -LiteralPath $IconPath)) { Remove-Item -LiteralPath $IconPath -Force }

    foreach ($pair in @(
        @{ Backup = $CliBackup; Destination = $CliPath },
        @{ Backup = $DesktopBackup; Destination = $DesktopAppPath },
        @{ Backup = $LauncherBackup; Destination = $LauncherPath },
        @{ Backup = $IconBackup; Destination = $IconPath }
    )) {
        if (Test-Path -LiteralPath $pair.Backup) {
            if (Test-Path -LiteralPath $pair.Destination) {
                Remove-Item -LiteralPath $pair.Destination -Force
            }
            Move-Item -LiteralPath $pair.Backup -Destination $pair.Destination -Force
        }
    }
    Remove-Item -LiteralPath $CliStage, $DesktopStage, $LauncherStage, $IconStage -Force -ErrorAction SilentlyContinue
    throw
}

# Keep the old binaries and launcher available until all four new files have
# been copied and verified successfully.
Remove-Item -LiteralPath $CliBackup, $DesktopBackup, $LauncherBackup, $IconBackup -Force -ErrorAction SilentlyContinue
Remove-Item -LiteralPath $CliStage, $DesktopStage, $LauncherStage, $IconStage, (Join-Path $InstallDir 'idios-tui.exe'), (Join-Path $InstallDir 'idios-tui-demo.exe') -Force -ErrorAction SilentlyContinue

if (-not $SkipPathUpdate) {
    $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $Entries = @($UserPath -split ';' | Where-Object { $_ })
    if (-not ($Entries | Where-Object { $_.TrimEnd('\') -ieq $InstallDir.TrimEnd('\') })) {
        $Entries += $InstallDir
        [Environment]::SetEnvironmentVariable('Path', ($Entries -join ';'), 'User')
        New-Item -ItemType File -Force -Path $PathMarker | Out-Null
    }
    if (-not (($env:PATH -split ';') | Where-Object { $_.TrimEnd('\') -ieq $InstallDir.TrimEnd('\') })) {
        $env:PATH = "$InstallDir;$env:PATH"
    }
}

$Shell = New-Object -ComObject WScript.Shell
$StartMenuDir = Join-Path $ProgramsDir 'IDIOS'
New-Item -ItemType Directory -Force -Path $DesktopDir, $StartMenuDir | Out-Null
foreach ($LinkPath in @((Join-Path $DesktopDir 'IDIOS.lnk'), (Join-Path $StartMenuDir 'IDIOS.lnk'))) {
    $Shortcut = $Shell.CreateShortcut($LinkPath)
    $Shortcut.TargetPath = Join-Path $env:SystemRoot 'System32\wscript.exe'
    $Shortcut.Arguments = '//B "' + $LauncherPath + '"'
    $Shortcut.WorkingDirectory = $InstallDir
    $Shortcut.IconLocation = $IconPath + ',0'
    $Shortcut.Description = 'Start IDIOS and open the local workspace'
    $Shortcut.Save()
}
$ToastHelper = Join-Path $Root 'packaging/windows/register-toast.ps1'
$StartMenuLink = Join-Path $StartMenuDir 'IDIOS.lnk'
& (Join-Path $env:SystemRoot 'System32\\WindowsPowerShell\\v1.0\\powershell.exe') -NoProfile -ExecutionPolicy Bypass -File $ToastHelper -ShortcutPath $StartMenuLink -AppID 'IDIOS.Desktop' -DisplayName 'IDIOS' -IconPath $IconPath
if ($LASTEXITCODE -ne 0) { throw 'Could not register the IDIOS Windows toast notification identity.' }
Write-Host "Installed IDIOS local build to $InstallDir" -ForegroundColor Green
Write-Host 'Native desktop app, Desktop and Start Menu shortcuts installed.'
