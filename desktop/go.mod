module desktop

go 1.26.0

require (
	beamsync v0.0.0-00010101000000-000000000000
	github.com/wailsapp/wails/v3 v3.0.0
)

require (
	github.com/adrg/xdg v0.5.3 // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/faiface/beep v1.1.0 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/hajimehoshi/oto v0.7.1 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	golang.org/x/exp/shiny v0.0.0-20251125195548-87e1e737ad39 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/mobile v0.0.0-20251209145715-2553ed8ce294 // indirect
	golang.org/x/sys v0.48.0 // indirect
)

// replace github.com/wailsapp/wails/v2 v2.11.0 => /home/pranav/go/pkg/mod

replace beamsync => ../beamsync
