package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	wailsApp := application.New(application.Options{
		Name:        "BeamSync",
		Description: "Fast LAN file transfer between desktop and mobile",
		Services: []application.Service{
			application.NewService(app),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	// The service needs the application handle for events and dialogs. It is
	// set before Run so ServiceStartup and every frontend call can use it.
	app.setWailsApp(wailsApp)

	window := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "BeamSync",
		Width:            1024,
		Height:           868,
		BackgroundColour: application.NewRGB(27, 38, 54),
		URL:              "/",
		EnableFileDrop:   true,
	})

	// Wails v3 handles OS file drops in Go. Bridge them to the existing
	// frontend drop flow, which expects absolute paths rather than File objects.
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		app.emitNativeFileDrop(event.Context().DroppedFiles())
	})

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
