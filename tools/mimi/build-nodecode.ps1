[CmdletBinding()]
param(
  [string]$OutputDirectory = (Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) 'dist\mimi-nodecode')
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$vendor = Join-Path $repo 'internal\mimi\nodecode\vendor\nodecode'
$releaseCommit = '4512b74b29585f9d1260edfc60c444ddaa99037e'
$cellsCommit = 'bbe46ac69bd010a2302272b450a87259d173b382'
$quicklispDist = 'http://beta.quicklisp.org/dist/quicklisp/2026-01-01/distinfo.txt'

if (-not (Test-Path (Join-Path $vendor 'nodecode.asd'))) {
  throw "Vendored Nodecode source not found at $vendor"
}

$sbclCommand = Get-Command sbcl.exe -ErrorAction SilentlyContinue
if (-not $sbclCommand) {
  throw 'SBCL 2.6.8 x64 is required. Install it and put sbcl.exe on PATH.'
}
$sbcl = $sbclCommand.Source
$sbclVersion = (& $sbcl --version | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $sbclVersion -notmatch '2\.6\.8') {
  throw "Expected SBCL 2.6.8 x64; found '$sbclVersion'."
}

function Find-Dll([string]$Name, [string[]]$ExtraDirectories = @()) {
  foreach ($directory in @($ExtraDirectories) + ($env:PATH -split ';')) {
    if ([string]::IsNullOrWhiteSpace($directory)) { continue }
    $candidate = Join-Path $directory $Name
    if (Test-Path $candidate -PathType Leaf) { return (Resolve-Path $candidate).Path }
  }
  return $null
}

$sqliteDir = @()
if ($env:IDIOS_NODECODE_SQLITE_DIR) { $sqliteDir += $env:IDIOS_NODECODE_SQLITE_DIR }
$sqlite = Find-Dll 'libsqlite3.dll' $sqliteDir
if (-not $sqlite) {
  throw 'libsqlite3.dll is required. Set IDIOS_NODECODE_SQLITE_DIR to its directory.'
}

$opensslDir = @()
if ($env:IDIOS_NODECODE_OPENSSL_DIR) { $opensslDir += $env:IDIOS_NODECODE_OPENSSL_DIR }
$git = Get-Command git.exe -ErrorAction SilentlyContinue
if ($git) {
  $gitRoot = Split-Path -Parent (Split-Path -Parent $git.Source)
  $opensslDir += (Join-Path $gitRoot 'mingw64\bin')
}
$ssl = Find-Dll 'libssl-3-x64.dll' $opensslDir
$crypto = Find-Dll 'libcrypto-3-x64.dll' $opensslDir
if (-not $ssl -or -not $crypto) {
  throw 'OpenSSL 3 x64 DLLs are required. Set IDIOS_NODECODE_OPENSSL_DIR or install Git for Windows.'
}

$lispHome = if ($env:HOME) { $env:HOME } else { $HOME }
$quicklispSetup = Join-Path $lispHome 'quicklisp\setup.lisp'
if (-not (Test-Path $quicklispSetup)) {
  Write-Host 'Installing Quicklisp (Nodecode dependencies are resolved from its pinned 2026-01-01 dist).'
  $bootstrap = Join-Path $env:TEMP 'idios-quicklisp.lisp'
  Invoke-WebRequest -Uri 'https://beta.quicklisp.org/quicklisp.lisp' -OutFile $bootstrap
  & $sbcl --noinform --non-interactive --load $bootstrap --eval '(quicklisp-quickstart:install)'
  if ($LASTEXITCODE -ne 0 -or -not (Test-Path $quicklispSetup)) {
    throw 'Quicklisp bootstrap failed.'
  }
}

$stage = Join-Path $env:TEMP ('idios-nodecode-' + [guid]::NewGuid().ToString('N'))
$out = [IO.Path]::GetFullPath($OutputDirectory)
$buildMarker = Join-Path $out '.idios-nodecode-source-build'
if (Test-Path $out) {
  if (Test-Path $buildMarker) {
    Remove-Item -LiteralPath $out -Recurse -Force
  } elseif (@(Get-ChildItem -LiteralPath $out -Force).Count -gt 0) {
    throw "Output directory is not empty and is not an IDIOS Nodecode build: $out"
  }
}
try {
  New-Item -ItemType Directory -Path $stage | Out-Null
  $stageSrc = Join-Path $stage 'src'
  New-Item -ItemType Directory -Path $stageSrc | Out-Null

  Copy-Item (Join-Path $vendor 'src') (Join-Path $stageSrc 'src') -Recurse
  Copy-Item (Join-Path $vendor 'nodecode.asd') $stageSrc
  $themeDirectory = Join-Path $stageSrc 'resources\config\themes'
  New-Item -ItemType Directory -Path $themeDirectory -Force | Out-Null
  Copy-Item (Join-Path $vendor 'resources\config\themes\default.json') $themeDirectory

  $contextSource = Join-Path $vendor 'cells\tools\nodecode-context'
  $contextTarget = Join-Path $stageSrc 'cells\context'
  New-Item -ItemType Directory -Path $contextTarget -Force | Out-Null
  Copy-Item (Join-Path $contextSource '*') $contextTarget -Recurse
  @('https://github.com/nodecode-ai/cells', $cellsCommit, 'tools/nodecode-context') |
    Set-Content -Path (Join-Path $contextTarget '.bundle') -Encoding ascii
  $bundleJson = '{"git":"https://github.com/nodecode-ai/cells","commit":"' + $cellsCommit + '","cells":{"context":"tools/nodecode-context"}}'
  Set-Content -Path (Join-Path $stageSrc 'cells\bundle.json') -Value $bundleJson -Encoding ascii

  Copy-Item $sqlite $stage
  Copy-Item $ssl $stage
  Copy-Item $crypto $stage
  $env:PATH = "$stage;$env:PATH"

  # Never bake a developer's personal Nodecode home, provider key, endpoint,
  # or session into the dumped Lisp image.
  Get-ChildItem Env: | Where-Object {
    $_.Name -like 'NODECODE_*' -and $_.Name -ne 'NODECODE_BUILD_COMMIT'
  } | ForEach-Object { Remove-Item ("Env:" + $_.Name) }
  $env:NODECODE_BUILD_COMMIT = $releaseCommit.Substring(0, 9)

  $setupLisp = $quicklispSetup.Replace('\', '/')
  $buildLisp = @"
(require :asdf)
(load #P"$setupLisp")
(let ((installed (uiop:symbol-call :ql-dist :find-dist "quicklisp")))
  (unless (and installed
               (equal (uiop:symbol-call :ql-dist :version installed) "2026-01-01"))
    (uiop:symbol-call :ql-dist :install-dist "$quicklispDist" :replace t :prompt nil)))
(push (truename "./") asdf:*central-registry*)
(push (truename "cells/context/") asdf:*central-registry*)
(uiop:symbol-call :ql :quickload "nodecode" :silent t)
(asdf:make :nodecode/bin :force (list "nodecode/bin"))
"@
  $buildFile = Join-Path $stage 'build-nodecode.lisp'
  Set-Content -Path $buildFile -Value $buildLisp -Encoding ascii

  Push-Location $stageSrc
  try {
    & $sbcl --dynamic-space-size 8192 --control-stack-size 8MB --noinform --non-interactive --load $buildFile
    if ($LASTEXITCODE -ne 0) { throw "SBCL Nodecode source build failed ($LASTEXITCODE)." }
  } finally {
    Pop-Location
  }

  $builtExe = Join-Path $stageSrc 'nodecode.exe'
  if (-not (Test-Path $builtExe)) {
    $builtExe = Join-Path $stageSrc 'nodecode'
  }
  if (-not (Test-Path $builtExe)) {
    throw 'ASDF completed but did not produce nodecode.exe.'
  }

  New-Item -ItemType Directory -Path $out -Force | Out-Null
  Set-Content -Path $buildMarker -Value ($releaseCommit + ' ' + $cellsCommit) -Encoding ascii
  $runtimeSrc = Join-Path $out 'src'
  New-Item -ItemType Directory -Path (Join-Path $runtimeSrc 'src') -Force | Out-Null
  New-Item -ItemType Directory -Path (Join-Path $runtimeSrc 'cells\context') -Force | Out-Null
  New-Item -ItemType Directory -Path (Join-Path $runtimeSrc 'fasl') -Force | Out-Null
  Copy-Item (Join-Path $vendor 'src\*') (Join-Path $runtimeSrc 'src') -Recurse
  Copy-Item (Join-Path $vendor 'nodecode.asd') (Join-Path $runtimeSrc 'nodecode.asd')
  Copy-Item (Join-Path $contextSource '*') (Join-Path $runtimeSrc 'cells\context') -Recurse
  Copy-Item (Join-Path $contextTarget '.bundle') (Join-Path $runtimeSrc 'cells\context\.bundle')
  Copy-Item (Join-Path $stageSrc 'cells\bundle.json') (Join-Path $runtimeSrc 'cells\bundle.json')
  Copy-Item $builtExe (Join-Path $out 'nodecode.exe')
  Copy-Item $sqlite $out
  Copy-Item $ssl $out
  Copy-Item $crypto $out
  Copy-Item (Join-Path $vendor 'LICENSE') $out
  Copy-Item (Join-Path $vendor 'NOTICE') $out
  Copy-Item (Join-Path $vendor 'UPSTREAM.md') $out

  $versionOutput = (& (Join-Path $out 'nodecode.exe') --version | Out-String).Trim()
  if ($LASTEXITCODE -ne 0 -or $versionOutput -notmatch 'nodecode') {
    throw "Source-built Nodecode version smoke test failed: '$versionOutput'."
  }
  Write-Host "Built $versionOutput from vendored source into $out"
} finally {
  if (Test-Path $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
}
