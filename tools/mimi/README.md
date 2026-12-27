# Build Mimi's vendored Nodecode runtime

This builds Nodecode v0.1.23 from the source already vendored in IDIOS. It does not download the Nodecode repository or a prebuilt Nodecode release.

## Windows x64 prerequisites

- SBCL 2.6.8 x64 on `PATH`.
- Quicklisp installed for the current Windows user. If absent, the script bootstraps it.
- `libsqlite3.dll`; set `IDIOS_NODECODE_SQLITE_DIR` to its directory.
- OpenSSL 3 x64 DLLs `libssl-3-x64.dll` and `libcrypto-3-x64.dll`. The script checks `IDIOS_NODECODE_OPENSSL_DIR` and then Git for Windows' `mingw64\bin`.
- Network access for Quicklisp's pinned 2026-01-01 distribution and the Lisp dependencies it resolves.

The SBCL version and dependency DLLs are intentionally explicit: a source tree alone cannot produce a Windows executable without its compiler and native libraries.

## Build

From the repository root in PowerShell:

```powershell
$env:IDIOS_NODECODE_SQLITE_DIR = 'C:\path\to\sqlite'
$env:IDIOS_NODECODE_OPENSSL_DIR = 'C:\Program Files\Git\mingw64\bin'
.\tools\mimi\build-nodecode.ps1
```

Or choose an output directory:

```powershell
.\tools\mimi\build-nodecode.ps1 -OutputDirectory 'D:\build\mimi-nodecode'
```

The output is a Nodecode distribution root suitable for the existing `nodecode.RPCEngine` path contract: `nodecode.exe`, the runtime DLLs, and `src\src`, `src\cells\context`, a reduced `src\cells\bundle.json` that names only the vendored context Cell, `src\fasl`, and `src\nodecode.asd`. The executable is smoke-tested with `--version`.

## Security boundary

A successful source build does not make Nodecode safe to launch with host privileges. The executable must remain behind Mimi's production OS sandbox, broker and model proxy. The current `SandboxLauncher` contract intentionally fails closed when no real launcher is supplied; this build script does not weaken that rule.


## Optional persistent-RPC integration test

After building the distribution, run the real Nodecode RPC adapter against the local fake model used by IDIOS' integration test:

```powershell
$env:IDIOS_NODECODE_BIN = (Resolve-Path '.\dist\mimi-nodecode\nodecode.exe').Path
go test ./internal/mimi/nodecode/ -run Real -v
```

The test sends two plain-text turns through one process and checks cursor resume after restart. Its fake model never requests tools, the broker is a local stub, and the unsandboxed launcher exists only in this test. It is not a production launch path.
