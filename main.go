package main

import (
	"context"
	"fmt"
	"os"
	stdruntime "runtime"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func init() {
	// 满足原生窗口事件循环对主线程锁定的要求
	stdruntime.LockOSThread()
}

func main() {
	// 单实例检查：若已有实例在运行则唤醒之并退出
	if checkAndActivateExisting() {
		return
	}

	backend := NewApp()
	listener, err := backend.startSingleInstanceListener()
	if err == nil {
		backend.instanceListener = listener
	} else {
		fmt.Printf("[WARN] Failed to start single instance listener: %v\n", err)
	}
	defer func() {
		if backend.instanceListener != nil {
			backend.instanceListener.Close()
		}
		_ = os.Remove(getLockFilePath())
	}()

	backend.startup(context.Background())
	defer backend.shutdown(context.Background())

	winIcon := decodeWindowIcon()

	err = vivaapp.RunApplication(func(vivaApp *vivaapp.Application) error {
		delivery := vivaApp.Delivery()
		invalidator := &vivaapp.Invalidator{}
		model := NewWorkbenchModel(backend, delivery, invalidator)
		model.loadInitialData()

		var mainWin *vivaapp.Window

		showMainWindow := func() {
			if mainWin != nil && !mainWin.Closed() {
				mainWin.Show()
			}
		}

		quitApp := func() {
			backend.reallyExit = true
			if mainWin != nil && !mainWin.Closed() {
				mainWin.Close()
			}
			vivaApp.Quit()
		}

		// 单实例唤醒回调通过 Delivery 安全投递到 Viva 主线程
		backend.onShowWindow = func() {
			if delivery != nil {
				delivery.Post(showMainWindow)
			}
		}
		backend.onQuitApp = func() {
			if delivery != nil {
				delivery.Post(quitApp)
			}
		}

		trayItem := setupVivaSystray(vivaApp, winIcon, showMainWindow, quitApp)

		page := ui.NewPage(ui.PageConfig{
			View:        model.page,
			Theme:       &model.theme,
			Invalidator: invalidator,
		})

		baseCfg := vivaapp.Config{
			Title:       "Proto API Workbench",
			Icon:        winIcon,
			Width:       1360,
			Height:      840,
			MinWidth:    960,
			MinHeight:   640,
			Invalidator: invalidator,
			OnMinimize: func(minimized bool) {
				// 最小化时隐藏窗口到托盘（事件驱动，无轮询）
				if minimized && mainWin != nil && !mainWin.Closed() && !backend.reallyExit {
					mainWin.Hide()
				}
			},
			OnCloseRequest: func(allow func()) {
				if backend.reallyExit {
					allow()
					return
				}
				if mainWin != nil && !mainWin.Closed() {
					mainWin.Hide()
				}
			},
			OnClosed: func() {
				model.savePreferences()
				if trayItem != nil {
					trayItem.Remove()
				}
				vivaApp.Quit()
			},
		}

		winCfg := desktop.Configure(page, baseCfg)
		w, openErr := vivaApp.OpenWindow(winCfg, new(gfx.Canvas))
		if openErr != nil {
			return openErr
		}
		mainWin = w
		return nil
	})

	if err != nil {
		fmt.Printf("[ERROR] Viva application exited with error: %v\n", err)
		os.Exit(1)
	}
}
