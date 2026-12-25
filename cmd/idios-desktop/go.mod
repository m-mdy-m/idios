module idios/cmd/idios-desktop

go 1.26.0

toolchain go1.26.10

require (
	github.com/wailsapp/wails/v3 v3.2.0
	idios v0.0.0
)

replace idios => ../..
