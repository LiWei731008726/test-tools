package main

import (
	"context"
	_ "embed"
	stdruntime "runtime"
	"time"

	"github.com/gogpu/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed build/appicon.png
var iconData []byte

// setupSystray initializes the system tray icon and context menu
func (a *App) setupSystray() {
	go func() {
		stdruntime.LockOSThread()
		tray := systray.New()
		tray.SetIcon(iconData)
		tray.SetTooltip("gRPC Workbench")

		// Create menu
		menu := systray.NewMenu()

		menu.Add("显示打开程序", func() {
			if a.ctx != nil {
				runtime.WindowShow(a.ctx)
				runtime.WindowUnminimise(a.ctx)
			}
		})

		menu.AddSeparator()

		menu.Add("退出", func() {
			a.reallyExit = true
			if a.ctx != nil {
				runtime.Quit(a.ctx)
			}
			tray.Remove()
		})

		tray.SetMenu(menu)

		// Double click action to restore the window
		tray.OnDoubleClick(func() {
			if a.ctx != nil {
				runtime.WindowShow(a.ctx)
				runtime.WindowUnminimise(a.ctx)
			}
		})

		// Left click action to restore the window as well (good for user experience)
		tray.OnClick(func() {
			if a.ctx != nil {
				runtime.WindowShow(a.ctx)
				runtime.WindowUnminimise(a.ctx)
			}
		})

		tray.Show()
		_ = tray.Run()
	}()
}

// monitorMinimize polls the window state to hide it when minimized
func (a *App) monitorMinimize() {
	go func() {
		wasMinimised := false
		for {
			time.Sleep(200 * time.Millisecond)
			if a.ctx == nil {
				continue
			}
			isMinimised := runtime.WindowIsMinimised(a.ctx)
			if isMinimised && !wasMinimised {
				runtime.WindowHide(a.ctx)
				wasMinimised = true
			} else if !isMinimised {
				wasMinimised = false
			}
		}
	}()
}

// beforeClose is called before the window is closed (e.g. via clicking X)
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.reallyExit {
		return false // Allow actual shutdown
	}
	runtime.WindowHide(ctx)
	return true // Prevent actual shutdown, keep running in background
}
