package main

import (
	"fmt"

	"grpc-workbench/internal/db"

	"github.com/vivaui/viva/ui"
)

// page 是 Viva 主窗口的声明式根视图函数
func (m *WorkbenchModel) page() {
	theme := ui.PageTheme()

	// 全局快捷键绑定
	if ui.Shortcut(ui.Primary, "enter") {
		m.invokeCurrent()
	}
	if ui.Shortcut(ui.Primary, "s") {
		m.openSaveExampleModal()
	}
	if ui.Shortcut(ui.Primary, "k") {
		m.showLeftSidebar = true
		m.searchFocusTarget = "sidebar_search"
	}
	if ui.Shortcut(ui.Shift|ui.Alt, "f") {
		m.formatCurrentRequest()
	}

	ui.Column().Fill().Background(theme.Background).Children(func() {
		// 1. 顶部导航栏
		m.renderTopBar()

		// 2. 主体三栏工作区（左侧栏 | 中央请求响应区 | 右侧历史抽屉）
		ui.Row().Grow(1).FillWidth().Children(func() {
			if m.showLeftSidebar {
				pos := m.leftSplit.Pos
				if pos < 220 {
					pos = 300
				}
				ui.Column().
					Width(pos).
					FillHeight().
					Background(theme.Card).
					Children(func() {
						m.renderLeftSidebar()
					})

				ui.Splitter(&m.leftSplit).Mins(220, 480).SplitterThickness(1).Label("调整左侧栏宽度")
			}

			// 右侧区域：工作区 + 可选历史抽屉
			ui.Row().Grow(1).FillHeight().Children(func() {
				if m.showHistory {
					rightRatio := m.rightSplit.Ratio
					if rightRatio <= 0.35 || rightRatio >= 0.88 {
						rightRatio = 0.72
					}
					ui.Column().WidthPercent(rightRatio * 100).FillHeight().Children(func() {
						m.renderWorkspace()
					})
					ui.Splitter(&m.rightSplit).Mins(420, 240).SplitterThickness(1).Label("调整历史栏宽度")
					ui.Column().
						Grow(1).
						FillHeight().
						Background(theme.Card).
						Children(func() {
							m.renderHistoryDrawer()
						})
				} else {
					ui.Column().Grow(1).FillHeight().Children(func() {
						m.renderWorkspace()
					})
				}
			})
		})
	})

	// 3. 模态弹窗层
	m.renderBatchConfigModal()
	m.renderImportModal()
	m.renderUpdateModal()
	m.renderEnvModal()
	m.renderSaveExampleModal()
	m.renderVersionsModal()
	m.renderConfirmModal()

	// 4. 全局 Toast 队列（必须位于页面最后声明）
	ui.Toasts(&m.toaster)
}

// renderTopBar 绘制顶部全局导航栏
func (m *WorkbenchModel) renderTopBar() {
	theme := ui.PageTheme()
	ui.Column().FillWidth().Children(func() {
		ui.Row().
			FillWidth().
			Height(48).
			PadX(12).
			Gap(10).
			Items(ui.Center).
			Background(theme.CardElevated).
			Children(func() {
				// 左侧栏展开/收起按钮
				sidebarLabel := "收起左侧栏"
				if !m.showLeftSidebar {
					sidebarLabel = "展开左侧栏"
				}
				if ui.Button(sidebarLabel).Ghost().Small().Clicked() {
					m.showLeftSidebar = !m.showLeftSidebar
					m.savePreferences()
				}

				// 品牌标志块与标题
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Column().Width(4).Height(18).Radius(2).Background(theme.Primary)
					ui.Text("Proto API Workbench").FontSize(15).Bold().Color(theme.Foreground)
				})

				ui.Spacer()

				// 环境选择与管理
				if len(m.envs) > 0 {
					envIDs := make([]int64, len(m.envs))
					for i, e := range m.envs {
						envIDs[i] = e.ID
					}
					selectedEnv := m.selectedEnvID
					if ui.Select(&selectedEnv, envIDs, func(id int64) string {
						for _, e := range m.envs {
							if e.ID == id {
								port := e.Port
								if ov, ok := m.projectOverrides[e.ID]; ok && ov.Port > 0 {
									port = ov.Port
								}
								tlsTag := ""
								if e.TLSEnabled {
									tlsTag = " [TLS]"
								}
								return fmt.Sprintf("%s (%s:%d)%s", e.Name, e.Host, port, tlsTag)
							}
						}
						return "选择环境"
					}).Width(220).Changed() {
						m.selectEnv(selectedEnv)
					}
				} else {
					ui.Text("暂无环境").FontSize(12).Muted()
				}

				if ui.Button("环境管理").Outline().Small().Clicked() {
					m.openEnvModal(nil)
				}

				if ui.Button("新建项目").Primary().Small().Clicked() {
					m.openImportModal()
				}

				themeLabel := "浅色"
				if !m.darkTheme {
					themeLabel = "深色"
				}
				if ui.Button(themeLabel).Ghost().Small().Clicked() {
					m.toggleTheme()
				}

				histBtnLabel := fmt.Sprintf("历史 (%d)", len(m.history))
				histBtn := ui.Button(histBtnLabel).Small()
				if m.showHistory {
					histBtn = histBtn.Secondary()
				} else {
					histBtn = histBtn.Outline()
				}
				if histBtn.Clicked() {
					m.showHistory = !m.showHistory
					m.savePreferences()
				}
			})
		hairlineH()
	})
}

// formatEnvOptionLabel 辅助格式化环境选项文本
func formatEnvOptionLabel(e db.Environment, ov *db.ProjectEnvConfig) string {
	port := e.Port
	if ov != nil && ov.Port > 0 {
		port = ov.Port
	}
	return fmt.Sprintf("%s (%s:%d)", e.Name, e.Host, port)
}
