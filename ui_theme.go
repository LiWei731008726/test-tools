package main

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// newWorkbenchTheme 构建 Obsidian Studio（深色）/ Porcelain Studio（浅色）现代开发者工作台主题
func newWorkbenchTheme(dark bool) gfx.Theme {
	var theme gfx.Theme
	if dark {
		theme = gfx.DarkTheme()
		theme.Background = gfx.RGB24(0x0B0D12)
		theme.Foreground = gfx.RGB24(0xE6EDF7)
		theme.Card = gfx.RGB24(0x11141B)
		theme.CardForeground = gfx.RGB24(0xE6EDF7)
		theme.CardElevated = gfx.RGB24(0x161A23)
		theme.Popover = gfx.RGB24(0x1A1F2B)
		theme.PopoverForeground = gfx.RGB24(0xE6EDF7)
		theme.Muted = gfx.RGB24(0x1C2230)
		theme.MutedForeground = gfx.RGB24(0x8B95A8)
		theme.Border = gfx.RGB24(0x232A3A)
		theme.Hover = gfx.RGB24(0x1E2534)
		theme.Input = gfx.RGB24(0x0E1117)
		theme.Primary = gfx.RGB24(0x3B82F6)
		theme.PrimaryForeground = gfx.RGB24(0xFFFFFF)
		theme.Selection = gfx.RGB24(0x2563EB).WithAlpha(0.32)
		theme.SelectionForeground = gfx.RGB24(0xFFFFFF)
		theme.Secondary = gfx.RGB24(0x202736)
		theme.SecondaryForeground = gfx.RGB24(0xD7E0EE)
		theme.Accent = gfx.RGB24(0x60A5FA)
		theme.AccentForeground = gfx.RGB24(0x0B0D12)
		theme.Ring = gfx.RGB24(0x60A5FA)
		theme.Success = gfx.RGB24(0x22C55E)
		theme.Warning = gfx.RGB24(0xF59E0B)
		theme.Danger = gfx.RGB24(0xF43F5E)
		theme.DangerForeground = gfx.RGB24(0xFFFFFF)
		theme.Info = gfx.RGB24(0x38BDF8)
	} else {
		theme = gfx.LightTheme()
		theme.Background = gfx.RGB24(0xF4F6FA)
		theme.Foreground = gfx.RGB24(0x0F172A)
		theme.Card = gfx.RGB24(0xFFFFFF)
		theme.CardForeground = gfx.RGB24(0x0F172A)
		theme.CardElevated = gfx.RGB24(0xF8FAFC)
		theme.Popover = gfx.RGB24(0xFFFFFF)
		theme.PopoverForeground = gfx.RGB24(0x0F172A)
		theme.Muted = gfx.RGB24(0xEEF2F7)
		theme.MutedForeground = gfx.RGB24(0x64748B)
		theme.Border = gfx.RGB24(0xE2E8F0)
		theme.Hover = gfx.RGB24(0xF1F5F9)
		theme.Input = gfx.RGB24(0xFFFFFF)
		theme.Primary = gfx.RGB24(0x2563EB)
		theme.PrimaryForeground = gfx.RGB24(0xFFFFFF)
		theme.Selection = gfx.RGB24(0x3B82F6).WithAlpha(0.18)
		theme.SelectionForeground = gfx.RGB24(0x0F172A)
		theme.Secondary = gfx.RGB24(0xE2E8F0)
		theme.SecondaryForeground = gfx.RGB24(0x1E293B)
		theme.Accent = gfx.RGB24(0x3B82F6)
		theme.AccentForeground = gfx.RGB24(0xFFFFFF)
		theme.Ring = gfx.RGB24(0x3B82F6)
		theme.Success = gfx.RGB24(0x16A34A)
		theme.Warning = gfx.RGB24(0xD97706)
		theme.Danger = gfx.RGB24(0xE11D48)
		theme.DangerForeground = gfx.RGB24(0xFFFFFF)
		theme.Info = gfx.RGB24(0x0284C7)
	}
	theme.Metrics.RadiusControl = 7
	theme.Metrics.RadiusSurface = 10
	theme.TooltipDelay = 350 * time.Millisecond
	return theme
}

// hairlineH 绘制 1px 横向细分割线，避免面板双边框堆叠
func hairlineH() ui.Box {
	theme := ui.PageTheme()
	return ui.Row().FillWidth().Height(1).Background(theme.Border)
}

// quietDeleteButton 绘制默认克制、悬停高亮危险色的删除按钮
func quietDeleteButton(label string) ui.Box {
	theme := ui.PageTheme()
	return ui.Button(label).
		Ghost().
		XSmall().
		Color(theme.MutedForeground).
		Hover(ui.Look{}.
			Background(theme.Danger.WithAlpha(0.14)).
			Color(theme.Danger))
}

// varTokenColor 返回模板变量（{{uuid}} 等）的专属前景色，与代码编辑器语法色呼应
func varTokenColor(dark bool) gfx.Color {
	if dark {
		return gfx.RGB24(0xF472B6)
	}
	return gfx.RGB24(0xDB2777)
}

// badgeChip 绘制统一风格的紧凑语义徽章标签
func badgeChip(text string, bg, fg gfx.Color) ui.Box {
	return ui.Text(text).
		FontSize(11).
		Bold().
		Color(fg).
		Background(bg).
		Radius(5).
		PadX(7).
		PadY(2)
}

// protocolBadge 绘制项目协议徽章（gRPC / REST / SOAP）
func protocolBadge(projectType string) ui.Box {
	theme := ui.PageTheme()
	switch projectType {
	case "restful":
		return badgeChip("REST", theme.Info.WithAlpha(0.16), theme.Info)
	case "soap":
		return badgeChip("SOAP", theme.Warning.WithAlpha(0.16), theme.Warning)
	default:
		return badgeChip("gRPC", theme.Primary.WithAlpha(0.16), theme.Primary)
	}
}

// httpMethodBadge 绘制 HTTP 动词或 SOAP 版本徽章
func httpMethodBadge(method string) ui.Box {
	theme := ui.PageTheme()
	switch method {
	case "GET":
		return badgeChip("GET", theme.Success.WithAlpha(0.16), theme.Success)
	case "POST":
		return badgeChip("POST", theme.Info.WithAlpha(0.16), theme.Info)
	case "PUT", "PATCH":
		return badgeChip(method, theme.Warning.WithAlpha(0.16), theme.Warning)
	case "DELETE":
		return badgeChip("DEL", theme.Danger.WithAlpha(0.16), theme.Danger)
	case "SOAP 1.2", "1.2":
		return badgeChip(method, theme.Warning.WithAlpha(0.18), theme.Warning)
	case "SOAP 1.1", "1.1":
		return badgeChip(method, theme.Info.WithAlpha(0.16), theme.Info)
	default:
		return badgeChip(method, theme.Muted, theme.MutedForeground)
	}
}

// statusBadge 绘制接口返回状态徽章
func statusBadge(status string) ui.Box {
	theme := ui.PageTheme()
	if status == "LOADED_EXAMPLE" {
		return badgeChip("样例参考", theme.Info.WithAlpha(0.16), theme.Info)
	}
	if status == "OK" || (len(status) >= 3 && status[0] == '2') {
		return badgeChip(status, theme.Success.WithAlpha(0.16), theme.Success)
	}
	if status == "PARTIAL" || status == "CANCELLED" || status == "已手动中断" {
		return badgeChip(status, theme.Warning.WithAlpha(0.16), theme.Warning)
	}
	return badgeChip(status, theme.Danger.WithAlpha(0.16), theme.Danger)
}

// kpiCard 绘制带左侧彩色强调条的批量结果指标卡片
func kpiCard(title, value, subtitle string, accent gfx.Color) ui.Box {
	theme := ui.PageTheme()
	return ui.Row().
		Grow(1).
		Background(theme.CardElevated).
		Border(1, theme.Border).
		Radius(theme.Metrics.RadiusSurface).
		Children(func() {
			ui.Column().Width(3).FillHeight().Background(accent)
			ui.Column().
				Grow(1).
				Pad(12).
				Gap(4).
				Children(func() {
					ui.Text(title).FontSize(11).Muted()
					ui.Text(value).FontSize(20).Bold().Color(accent)
					ui.Text(subtitle).FontSize(11).Muted().Ellipsis()
				})
		})
}

// emptyPanel 绘制居中空状态引导卡片
func emptyPanel(title, desc, actionLabel string, onAction func()) {
	theme := ui.PageTheme()
	ui.Column().
		Fill().
		Center().
		Pad(24).
		Children(func() {
			ui.Column().
				MaxWidth(500).
				Pad(28).
				Gap(12).
				Center().
				Background(theme.Card).
				Border(1, theme.Border).
				Radius(theme.Metrics.RadiusSurface).
				Children(func() {
					ui.Text(title).FontSize(18).Bold()
					ui.Paragraph(desc, 3).Muted().MaxWidth(440).TextCenter()
					if actionLabel != "" && onAction != nil {
						if ui.Button(actionLabel).Primary().Clicked() {
							onAction()
						}
					}
				})
		})
}
