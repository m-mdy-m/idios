# Build and run

## Build requirements

- Go 1.25+ and a C compiler for SQLite/CGO.
- The optional native desktop shell in `cmd/idios-desktop` uses Go 1.26.10+, Wails v3.2.0, and a platform WebView toolchain.
- Node.js 22+ and pnpm 9.15.4 for the Web bundle.
- GNU Make.

## Build

```sh
make build
```

Build output:

```text
dist/
  idios       # Linux/macOS
  idios.exe   # Windows
```

The release executable contains the compiled Web files. Node.js and pnpm are not required to run a released binary.

## Build the native desktop shell

The Wails shell is a separate Go module so the CLI and resident server keep their Go 1.25 baseline. Build it on the target operating system (cross-compiling a Wails GUI is not the supported developer path):

```sh
cd cmd/idios-desktop
go test ./...
go build -tags production -o idios-desktop .
```

Linux requires GCC, GTK4 and WebKitGTK 6.0 development packages; macOS requires Xcode Command Line Tools; Windows requires a C compiler and the WebView2 Runtime. Set `IDIOS_BINARY` to the path of the matching `idios` CLI during development when it is not beside the desktop executable. Release artifacts are built on native OS runners.

## Run the current build

```sh
make run-built
```

On Linux/macOS this rebuilds and starts `dist/idios`. On Windows the Make target uses `scripts/restart-built.ps1` to stop a previous IDIOS server on the configured local port, rebuild, and start the new executable. It refuses to stop an unrelated process.

## Run without building an executable

Start the Go server directly:

```sh
go run ./cmd/idios serve --no-open
```

To work on the Web client with hot reload, use a development server in one terminal and the Go API server in another:

```sh
# Terminal 1
make web-install
cd clients/web
pnpm dev

# Terminal 2, from the repository root
go run ./cmd/idios serve --no-open
```

The Web development server uses the Vite configuration in `clients/web/vite.config.ts`; API requests are routed to the local Go server.

## Build variables

- `GO` chooses the Go executable.
- `PNPM` chooses the pnpm command.
- `BIN_DIR` changes the output directory (default `dist`).
- `VERSION` sets the version embedded in the executable.
- `CGO_ENABLED` controls CGO; SQLite builds require it enabled.

On Windows, `scripts/build.ps1 -Version 3.1.0` can be called directly.
