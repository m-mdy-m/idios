$ErrorActionPreference = 'Stop'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$TestRoot = Join-Path $env:TEMP ("idios-local-install-smoke-" + [Guid]::NewGuid().ToString('N'))
$InstallDir = Join-Path $TestRoot 'install'
$DesktopDir = Join-Path $TestRoot 'Desktop'
$ProgramsDir = Join-Path $TestRoot 'Programs'
$DesktopShortcut = Join-Path $DesktopDir 'IDIOS.lnk'
$StartMenuShortcut = Join-Path $ProgramsDir 'IDIOS/IDIOS.lnk'
$PriorUserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
New-Item -ItemType Directory -Force -Path $DesktopDir, $ProgramsDir | Out-Null
try {
    & (Join-Path $PSScriptRoot 'install-local.ps1') -SourceDir (Join-Path $Root 'dist') -InstallDir $InstallDir -DesktopDirectory $DesktopDir -ProgramsDirectory $ProgramsDir -SkipPathUpdate
    foreach ($Name in @('idios.exe', 'idios-desktop.exe', 'launch-idios.vbs', 'idios.ico')) {
        if (-not (Test-Path -LiteralPath (Join-Path $InstallDir $Name) -PathType Leaf)) {
            throw "Local installation is missing $Name."
        }
    }
    foreach ($ShortcutPath in @($DesktopShortcut, $StartMenuShortcut)) {
        if (-not (Test-Path -LiteralPath $ShortcutPath -PathType Leaf)) {
            throw "Local installation did not create shortcut: $ShortcutPath"
        }
        $Shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($ShortcutPath)
        if ($Shortcut.TargetPath -notlike '*wscript.exe' -or $Shortcut.Arguments -notlike '*launch-idios.vbs*') {
            throw "Shortcut does not target the native desktop launcher: $ShortcutPath"
        }
    }
    $Launcher = Get-Content -LiteralPath (Join-Path $InstallDir 'launch-idios.vbs') -Raw
    if ($Launcher -notmatch 'idios-desktop\.exe') {
        throw 'Windows launcher does not start idios-desktop.exe.'
    }

    & (Join-Path $PSScriptRoot 'install-local.ps1') -InstallDir $InstallDir -DesktopDirectory $DesktopDir -ProgramsDirectory $ProgramsDir -SkipPathUpdate -Uninstall
    if (Test-Path -LiteralPath (Join-Path $InstallDir 'idios-desktop.exe')) {
        throw 'Uninstall left the native desktop executable behind.'
    }
    if (([Environment]::GetEnvironmentVariable('Path', 'User')) -ne $PriorUserPath) {
        throw 'Smoke test changed the current user PATH.'
    }
    if ((Test-Path -LiteralPath $DesktopShortcut) -or (Test-Path -LiteralPath $StartMenuShortcut)) {
        throw 'Uninstall left the test shortcuts behind.'
    }
    Write-Host 'PASS: local Windows install and uninstall include the native IDIOS Desktop app without touching the real user profile.'
} finally {
    if (Test-Path -LiteralPath $TestRoot) {
        Remove-Item -LiteralPath $TestRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
}
