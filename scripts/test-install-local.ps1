$ErrorActionPreference = 'Stop'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$InstallDir = Join-Path $env:TEMP ("idios-local-install-smoke-" + [Guid]::NewGuid().ToString('N'))
$DesktopShortcut = Join-Path ([Environment]::GetFolderPath('DesktopDirectory')) 'IDIOS.lnk'
$StartMenuShortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'IDIOS/IDIOS.lnk'
try {
    & (Join-Path $PSScriptRoot 'install-local.ps1') -SourceDir (Join-Path $Root 'dist') -InstallDir $InstallDir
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
    & (Join-Path $PSScriptRoot 'install-local.ps1') -InstallDir $InstallDir -Uninstall
    if (Test-Path -LiteralPath (Join-Path $InstallDir 'idios-desktop.exe')) {
        throw 'Uninstall left the native desktop executable behind.'
    }
    Write-Host 'PASS: local Windows install and uninstall include the native IDIOS Desktop app.'
} finally {
    if (Test-Path -LiteralPath $InstallDir) {
        Remove-Item -LiteralPath $InstallDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
