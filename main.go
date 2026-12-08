package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Check if already running
	if checkAndActivateExisting() {
		return
	}

	// Create an instance of the app structure
	app := NewApp()

	// Start single instance listener
	listener, err := app.startSingleInstanceListener()
	if err == nil {
		app.instanceListener = listener
	} else {
		fmt.Printf("Warning: failed to start single instance listener: %v\n", err)
	}
	defer func() {
		if app.instanceListener != nil {
			app.instanceListener.Close()
		}
		_ = os.Remove(getLockFilePath())
	}()

	// Create application with options
	err = wails.Run(&options.App{
		Title:            "Proto API Workbench",
		Width:            1360,
		Height:           840,
		MinWidth:         960,
		MinHeight:        640,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 12, G: 15, B: 20, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		OnBeforeClose:    app.beforeClose,
		Bind: []interface{}{
			app,
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
