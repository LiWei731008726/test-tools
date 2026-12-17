package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// newWorkbenchTheme 构建工作台主题，针对开发者深色/浅色界面调优对比度与圆角
func newWorkbenchTheme(dark bool) gfx.Theme {
	var theme gfx.Theme
	if dark {
		theme = gfx.DarkTheme()
		theme.Background = gfx.RGB24(0x0c0f14)
		theme.Card = gfx.RGB24(0x131820)
		theme.CardElevated = gfx.RGB24(0x19202b)
		theme.Popover = gfx.RGB24(0x181f29)
		theme.Muted = gfx.RGB24(0x1c2430)
		theme.Border = gfx.RGB24(0x273140)
		theme.Hover = gfx.RGB24(0x202a38)
		theme.Input = gfx.RGB24(0x11161d)
		theme.Primary = gfx.RGB24(0x14b8a6)
		theme.PrimaryForeground = gfx.RGB24(0x042f2e)
		theme.Accent = gfx.RGB24(0x2dd4bf)
		theme.Success = gfx.RGB24(0x22c55e)
		theme.Warning = gfx.RGB24(0xf59e0b)
		theme.Danger = gfx.RGB24(0xef4444)
		theme.Info = gfx.RGB24(0x38bdf8)
	} else {
		theme = gfx.LightTheme()
		theme.Primary = gfx.RGB24(0x0d9488)
		theme.PrimaryForeground = gfx.RGB24(0xffffff)
		theme.Success = gfx.RGB24(0x16a34a)
		theme.Warning = gfx.RGB24(0xd97706)
		theme.Danger = gfx.RGB24(0xdc2626)
		theme.Info = gfx.RGB24(0x0284c7)
	}
	theme.Metrics.RadiusControl = 6
	theme.Metrics.RadiusSurface = 8
	return theme
}

// badgeChip 绘制统一风格的紧凑徽章标签
func badgeChip(text string, bg, fg gfx.Color) ui.Box {
	return ui.Text(text).
		FontSize(11).
		Bold().
		Color(fg).
		Background(bg).
		Radius(4).
		PadX(6).
		PadY(2)
}

// protocolBadge 绘制项目协议徽章（gRPC / REST / SOAP）
func protocolBadge(projectType string) ui.Box {
	theme := ui.PageTheme()
	switch projectType {
	case "restful":
		return badgeChip("REST", theme.Info.WithAlpha(0.18), theme.Info)
	case "soap":
		return badgeChip("SOAP", theme.Warning.WithAlpha(0.18), theme.Warning)
	default:
		return badgeChip("gRPC", theme.Primary.WithAlpha(0.18), theme.Primary)
	}
}

// httpMethodBadge 绘制 HTTP 动词或 SOAP 版本徽章
func httpMethodBadge(method string) ui.Box {
	theme := ui.PageTheme()
	switch method {
	case "GET":
		return badgeChip("GET", theme.Success.WithAlpha(0.18), theme.Success)
	case "POST":
		return badgeChip("POST", theme.Info.WithAlpha(0.18), theme.Info)
	case "PUT", "PATCH":
		return badgeChip(method, theme.Warning.WithAlpha(0.18), theme.Warning)
	case "DELETE":
		return badgeChip("DEL", theme.Danger.WithAlpha(0.18), theme.Danger)
	case "SOAP 1.2", "1.2":
		return badgeChip(method, theme.Warning.WithAlpha(0.20), theme.Warning)
	case "SOAP 1.1", "1.1":
		return badgeChip(method, theme.Info.WithAlpha(0.18), theme.Info)
	default:
		return badgeChip(method, theme.Muted, theme.MutedForeground)
	}
}

// statusBadge 绘制接口返回状态徽章
func statusBadge(status string) ui.Box {
	theme := ui.PageTheme()
	if status == "LOADED_EXAMPLE" {
		return badgeChip("样例参考", theme.Info.WithAlpha(0.18), theme.Info)
	}
	if status == "OK" || (len(status) >= 3 && status[0] == '2') {
		return badgeChip(status, theme.Success.WithAlpha(0.18), theme.Success)
	}
	if status == "PARTIAL" || status == "CANCELLED" || status == "已手动中断" {
		return badgeChip(status, theme.Warning.WithAlpha(0.18), theme.Warning)
	}
	return badgeChip(status, theme.Danger.WithAlpha(0.18), theme.Danger)
}

// kpiCard 绘制批量结果 4 宫格指标卡片
func kpiCard(title, value, subtitle string, accent gfx.Color) ui.Box {
	theme := ui.PageTheme()
	return ui.Column().
		Grow(1).
		Pad(12).
		Gap(4).
		Background(theme.CardElevated).
		Border(1, theme.Border).
		Radius(theme.Metrics.RadiusSurface).
		Children(func() {
			ui.Text(title).FontSize(12).Muted()
			ui.Text(value).FontSize(20).Bold().Color(accent)
			ui.Text(subtitle).FontSize(11).Muted().Ellipsis()
		})
}

// emptyPanel 绘制居中空状态引导卡片
func emptyPanel(title, desc, actionLabel string, onAction func()) {
	ui.Column().
		Fill().
		Center().
		Pad(24).
		Gap(12).
		Children(func() {
			ui.Text(title).FontSize(18).Bold()
			ui.Paragraph(desc, 3).Muted().MaxWidth(480).TextCenter()
			if actionLabel != "" && onAction != nil {
				if ui.Button(actionLabel).Primary().Clicked() {
					onAction()
				}
			}
		})
}
