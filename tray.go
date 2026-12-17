package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	_ "image/png"

	vivaapp "github.com/vivaui/viva/app"
)

//go:embed build/appicon.png
var iconData []byte

// decodeWindowIcon 将嵌入的 PNG 图标解码为 Viva 所需的 RGBA 像素格式
func decodeWindowIcon() vivaapp.WindowIcon {
	img, _, err := image.Decode(bytes.NewReader(iconData))
	if err != nil {
		fmt.Printf("[WARN] Failed to decode embedded appicon.png: %v\n", err)
		return vivaapp.WindowIcon{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	size := w
	if h < size {
		size = h
	}
	if size <= 0 {
		return vivaapp.WindowIcon{}
	}
	rgba := make([]byte, size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			idx := (y*size + x) * 4
			rgba[idx] = uint8(r >> 8)
			rgba[idx+1] = uint8(g >> 8)
			rgba[idx+2] = uint8(bl >> 8)
			rgba[idx+3] = uint8(a >> 8)
		}
	}
	return vivaapp.WindowIcon{
		Size: size,
		RGBA: rgba,
	}
}

// setupVivaSystray 使用 Viva 原生 StatusItem 注册系统托盘与右键菜单（事件驱动，无轮询）
func setupVivaSystray(vivaApp *vivaapp.Application, winIcon vivaapp.WindowIcon, onShow func(), onQuit func()) *vivaapp.StatusItem {
	if vivaApp == nil {
		return nil
	}
	var statusIcon vivaapp.StatusIcon
	if winIcon.Size > 0 && len(winIcon.RGBA) > 0 {
		statusIcon = winIcon.StatusIcon(32)
	}
	item, err := vivaApp.AddStatusItem(vivaapp.StatusItemConfig{
		Tooltip: "Proto API Workbench",
		Icon:    statusIcon,
		OnClick: func(vivaapp.StatusClick) {
			if onShow != nil {
				onShow()
			}
		},
		Menu: func() []vivaapp.MenuItem {
			return []vivaapp.MenuItem{
				{
					Title: "显示主窗口",
					ID:    "show",
					OnSelect: func() {
						if onShow != nil {
							onShow()
						}
					},
				},
				{
					Separator: true,
				},
				{
					Title: "退出",
					ID:    "quit",
					OnSelect: func() {
						if onQuit != nil {
							onQuit()
						}
					},
				},
			}
		},
	})
	if err != nil {
		fmt.Printf("[WARN] Failed to register system tray item: %v\n", err)
		return nil
	}
	fmt.Printf("[INFO] Viva native system tray registered\n")
	return item
}
