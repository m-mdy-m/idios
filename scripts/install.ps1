$ErrorActionPreference = 'Stop'
$Owner = 'm-mdy-m'
$Repo = 'idios'
$InstallDir = if ($env:IDIOS_INSTALL_DIR) { $env:IDIOS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\IDIOS' }
$ApiUrl = "https://api.github.com/repos/$Owner/$Repo/releases/latest"
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $TempDir | Out-Null
try {
    $Release = Invoke-RestMethod -Uri $ApiUrl -Headers @{ 'Accept' = 'application/vnd.github+json'; 'User-Agent' = 'IDIOS-Installer' }
    $Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) { 'X64' { 'amd64' } 'Arm64' { 'arm64' } default { throw "Unsupported CPU architecture: $($_)" } }
    $Asset = "idios-$($Release.tag_name)-windows-$Arch.zip"
    $BaseUrl = "https://github.com/$Owner/$Repo/releases/download/$($Release.tag_name)"
    $ArchivePath = Join-Path $TempDir $Asset
    $ChecksumsPath = Join-Path $TempDir 'SHA256SUMS'
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $ArchivePath
    Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $ChecksumsPath
    $Line = Get-Content -LiteralPath $ChecksumsPath | Where-Object { $Parts = $_ -split '\s+', 2; if ($Parts.Count -gt 1) { $Name = $Parts[1] -replace '^\*', ''; ($Name -eq $Asset) -or $Name.EndsWith('/' + $Asset) -or $Name.EndsWith('\' + $Asset) } } | Select-Object -First 1
    if (-not $Line) { throw "SHA256SUMS does not contain $Asset. Nothing was installed." }
    $Expected = ($Line -split '\s+')[0].ToLowerInvariant()
    $Actual = (Get-FileHash -LiteralPath $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Expected -ne $Actual) { throw 'IDIOS checksum verification failed. Nothing was installed.' }
    $Unpacked = Join-Path $TempDir 'unpacked'
    Expand-Archive -LiteralPath $ArchivePath -DestinationPath $Unpacked -Force
    $Cli = Join-Path $Unpacked 'idios.exe'
    $DesktopApp = Join-Path $Unpacked 'idios-desktop.exe'
    $Launcher = Join-Path $Unpacked 'launch-idios.vbs'
    $Icon = Join-Path $Unpacked 'idios.ico'
    if (-not (Test-Path -LiteralPath $Cli)) { throw 'Release archive is missing idios.exe. Nothing was installed.' }
    if (-not (Test-Path -LiteralPath $DesktopApp)) { throw 'Release archive is missing idios-desktop.exe. Nothing was installed.' }
    if (-not (Test-Path -LiteralPath $Launcher)) { throw 'Release archive is missing launch-idios.vbs. Nothing was installed.' }
    if (-not (Test-Path -LiteralPath $Icon)) { throw 'Release archive is missing idios.ico. Nothing was installed.' }
    if (Test-Path -LiteralPath $InstallDir) {
        $running = Get-CimInstance Win32_Process | Where-Object { ($_.Name -in @('idios.exe', 'idios-desktop.exe', 'idios-tui.exe')) -and $_.ExecutablePath -and $_.ExecutablePath.StartsWith($InstallDir, [System.StringComparison]::OrdinalIgnoreCase) }
        if ($running) { throw 'Close IDIOS before running the installer, then run this script again.' }
    }
    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $CliPath = Join-Path $InstallDir 'idios.exe'
    $DesktopPath = Join-Path $InstallDir 'idios-desktop.exe'
    $Stage = Join-Path $InstallDir '.idios.new.exe'
    $DesktopStage = Join-Path $InstallDir '.idios-desktop.new.exe'
    $Backup = Join-Path $InstallDir '.idios.backup.exe'
    $DesktopBackup = Join-Path $InstallDir '.idios-desktop.backup.exe'
    Copy-Item -LiteralPath $Cli -Destination $Stage -Force
    Copy-Item -LiteralPath $DesktopApp -Destination $DesktopStage -Force
    $HadOldCli = Test-Path -LiteralPath $CliPath
    $HadOldDesktop = Test-Path -LiteralPath $DesktopPath
    try {
        if ($HadOldCli) { Move-Item -LiteralPath $CliPath -Destination $Backup -Force }
        if ($HadOldDesktop) { Move-Item -LiteralPath $DesktopPath -Destination $DesktopBackup -Force }
        Move-Item -LiteralPath $Stage -Destination $CliPath -Force
        Move-Item -LiteralPath $DesktopStage -Destination $DesktopPath -Force
    } catch {
        # Restore only files that were actually moved out of the way. A failed
        # first/second backup move must never delete the still-installed original.
        if ($HadOldCli) {
            if (Test-Path -LiteralPath $Backup) {
                Move-Item -LiteralPath $Backup -Destination $CliPath -Force -ErrorAction SilentlyContinue
            }
        } else {
            Remove-Item -LiteralPath $CliPath -Force -ErrorAction SilentlyContinue
        }
        if ($HadOldDesktop) {
            if (Test-Path -LiteralPath $DesktopBackup) {
                Move-Item -LiteralPath $DesktopBackup -Destination $DesktopPath -Force -ErrorAction SilentlyContinue
            }
        } else {
            Remove-Item -LiteralPath $DesktopPath -Force -ErrorAction SilentlyContinue
        }
        throw
    }
    Copy-Item -LiteralPath $Launcher -Destination (Join-Path $InstallDir 'launch-idios.vbs') -Force
    Copy-Item -LiteralPath $Icon -Destination (Join-Path $InstallDir 'idios.ico') -Force
    Remove-Item -LiteralPath $Backup, $DesktopBackup, (Join-Path $InstallDir 'idios-tui.exe'), (Join-Path $InstallDir 'idios-tui-demo.exe') -Force -ErrorAction SilentlyContinue
    $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $PathEntries = @($UserPath -split ';' | Where-Object { $_ })
    if (-not ($PathEntries | Where-Object { $_.TrimEnd('\') -ieq $InstallDir.TrimEnd('\') })) { $PathEntries += $InstallDir; [Environment]::SetEnvironmentVariable('Path', ($PathEntries -join ';'), 'User') }
    if (-not (($env:PATH -split ';') | Where-Object { $_.TrimEnd('\') -ieq $InstallDir.TrimEnd('\') })) { $env:PATH = "$InstallDir;$env:PATH" }
    $Shell = New-Object -ComObject WScript.Shell
    $Desktop = [Environment]::GetFolderPath('DesktopDirectory')
    $StartMenu = Join-Path ([Environment]::GetFolderPath('Programs')) 'IDIOS'
    New-Item -ItemType Directory -Force -Path $StartMenu | Out-Null
    foreach ($LinkPath in @((Join-Path $Desktop 'IDIOS.lnk'), (Join-Path $StartMenu 'IDIOS.lnk'))) {
        $Shortcut = $Shell.CreateShortcut($LinkPath)
        $Shortcut.TargetPath = Join-Path $env:SystemRoot 'System32\wscript.exe'
        $Shortcut.Arguments = '//B "' + (Join-Path $InstallDir 'launch-idios.vbs') + '"'
        $Shortcut.WorkingDirectory = $InstallDir
        $Shortcut.IconLocation = (Join-Path $InstallDir 'idios.ico') + ',0'
        $Shortcut.Description = 'Open the native IDIOS desktop workspace'
        $Shortcut.Save()
    }
    $ToastHelper = Join-Path $TempDir 'register-toast.ps1'
    Invoke-WebRequest -Uri "https://raw.githubusercontent.com/$Owner/$Repo/$($Release.tag_name)/packaging/windows/register-toast.ps1" -OutFile $ToastHelper
    $ExpectedToastHelperHash = '636323E6844B804613CBB578B2BFD76BD4F7B62A8CDF220263003700053ECF87'
    $ActualToastHelperHash = (Get-FileHash -LiteralPath $ToastHelper -Algorithm SHA256).Hash
    if ($ActualToastHelperHash -ne $ExpectedToastHelperHash) {
        throw 'The downloaded IDIOS toast registration helper failed SHA-256 verification.'
    }
    $StartMenuLink = Join-Path $StartMenu 'IDIOS.lnk'
    & (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') -NoProfile -ExecutionPolicy Bypass -File $ToastHelper -ShortcutPath $StartMenuLink -AppID 'IDIOS.Desktop' -DisplayName 'IDIOS' -IconPath (Join-Path $InstallDir 'idios.ico')
    if ($LASTEXITCODE -ne 0) { throw 'Could not register the IDIOS Windows toast notification identity.' }
    Write-Host "Installed IDIOS $($Release.tag_name -replace '^v', '') to $InstallDir" -ForegroundColor Green
    Write-Host 'Desktop and Start Menu shortcuts created. Double-click IDIOS to open the native desktop workspace.'
} finally { Remove-Item -LiteralPath $TempDir -Recurse -Force -ErrorAction SilentlyContinue }
