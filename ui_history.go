package main

import (
	"fmt"
	"strings"

	"grpc-workbench/internal/db"

	"github.com/vivaui/viva/ui"
)

// renderHistoryDrawer 绘制右侧可折叠调用历史抽屉
func (m *WorkbenchModel) renderHistoryDrawer() {
	theme := ui.PageTheme()

	filtered := m.filteredHistory()
	totalCount := len(filtered)
	pageSize := m.historyPageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	totalPages := (totalCount + pageSize - 1) / pageSize
	if totalPages == 0 {
		totalPages = 1
	}
	if m.historyPage > totalPages {
		m.historyPage = totalPages
	}
	if m.historyPage < 1 {
		m.historyPage = 1
	}

	startIdx := (m.historyPage - 1) * pageSize
	endIdx := startIdx + pageSize
	if endIdx > totalCount {
		endIdx = totalCount
	}
	var pageItems []db.CallHistory
	if startIdx < totalCount {
		pageItems = filtered[startIdx:endIdx]
	}

	ui.Column().Fill().Pad(10).Gap(8).Children(func() {
		// 标题栏
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(fmt.Sprintf("调用历史 (%d)", totalCount)).FontSize(13).Bold().Grow(1)
			if len(m.history) > 0 {
				if quietDeleteButton("清空").Clicked() {
					m.confirmOpen = true
					m.confirmTitle = "清空历史记录"
					m.confirmMessage = "确定要清空全部调用历史记录吗？此操作不可恢复。"
					m.confirmAction = func() {
						if err := m.app.ClearCallHistory(); err != nil {
							m.showToast(ui.ToastError, "清空历史失败: "+err.Error())
							return
						}
						m.history = nil
						m.activeHistoryID = 0
						m.showToast(ui.ToastSuccess, "历史记录已清空")
					}
				}
			}
			if ui.Button("收起").Ghost().XSmall().Clicked() {
				m.showHistory = false
				m.savePreferences()
			}
		})

		// 搜索与状态筛选
		if len(m.history) > 0 {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.TextField(&m.historySearch, "筛选历史", "筛选方法/服务/环境/状态").Grow(1)
				if m.historySearch != "" {
					if ui.Button("清空").Ghost().XSmall().Clicked() {
						m.historySearch = ""
						m.historyPage = 1
					}
				}
			})

			filters := []string{"all", "ok", "err"}
			if m.selectedProjectID > 0 {
				filters = append(filters, "project")
			}
			if ui.Choice(&m.historyFilter, filters, func(f string) string {
				switch f {
				case "ok":
					return "成功"
				case "err":
					return "失败"
				case "project":
					return "当前项目"
				default:
					return "全部"
				}
			}).FillWidth().Changed() {
				m.historyPage = 1
			}
		}

		// 历史卡片列表
		ui.Scroll().Grow(1).FillWidth().Scrollbars().Gap(6).Children(func() {
			if len(m.history) == 0 {
				ui.Text("暂无历史调用记录").FontSize(12).Muted().PadY(16)
				return
			}
			if len(pageItems) == 0 {
				ui.Text("当前筛选条件下无匹配记录").FontSize(12).Muted().PadY(16)
				return
			}
			for _, h := range pageItems {
				hCopy := h
				isActive := m.activeHistoryID == hCopy.ID
				ui.KeyInt(int(hCopy.ID))
				card := ui.Row().
					FillWidth().
					Pad(8).
					Gap(8).
					Radius(8).
					Background(theme.CardElevated).
					Border(1, theme.Border).
					Hover(ui.Look{}.Background(theme.Hover))
				if isActive {
					card = card.Background(theme.Primary.WithAlpha(0.10)).Border(1, theme.Primary)
				}
				clicked := card.Hit(ui.ID(), "历史记录 "+hCopy.MethodName).Children(func() {
					if isActive {
						ui.Column().Width(3).FillHeight().Radius(2).Background(theme.Primary)
					}
					ui.Column().Grow(1).Gap(4).Children(func() {
						ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
							if hCopy.IsBatch {
								badgeChip("批量", theme.Warning.WithAlpha(0.18), theme.Warning)
							}
							ui.Text(hCopy.MethodName).FontSize(12).Bold().Ellipsis().Grow(1)
							statusBadge(hCopy.GRPCStatus)
						})
						svcLine := hCopy.ServiceName
						if hCopy.ProjectName != "" {
							svcLine = hCopy.ProjectName + " · " + svcLine
						}
						ui.Text(svcLine).FontSize(11).Muted().Ellipsis()
						if hCopy.IsBatch && hCopy.BatchSummary != "" {
							ui.Text(hCopy.BatchSummary).FontSize(11).Color(theme.Warning).Ellipsis()
						}
						ui.Row().FillWidth().Items(ui.Center).Children(func() {
							envName := hCopy.EnvironmentName
							if envName == "" {
								envName = "未知环境"
							}
							ui.Text(envName).FontSize(11).Muted().Ellipsis().Grow(1)
							rel := formatRelativeTime(hCopy.CreatedAt)
							metaText := fmt.Sprintf("%dms", hCopy.ElapsedMS)
							if rel != "" {
								metaText = rel + " · " + metaText
							}
							ui.Text(metaText).FontSize(11).Muted()
						})
					})
				}).Clicked()
				if clicked {
					m.restoreHistory(hCopy)
				}
			}
		})

		// 分页栏
		if totalCount > 0 {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				sizes := []int{10, 20, 50, 100}
				if ui.Select(&m.historyPageSize, sizes, func(s int) string {
					return fmt.Sprintf("%d 条/页", s)
				}).Width(96).XSmall().Changed() {
					m.historyPage = 1
					m.savePreferences()
				}
				ui.Spacer()
				if ui.Button("上一页").Outline().XSmall().Disabled(m.historyPage <= 1).Clicked() {
					m.historyPage--
				}
				ui.Text(fmt.Sprintf("%d / %d", m.historyPage, totalPages)).FontSize(11).Muted()
				if ui.Button("下一页").Outline().XSmall().Disabled(m.historyPage >= totalPages).Clicked() {
					m.historyPage++
				}
			})
		}
	})
}

func (m *WorkbenchModel) filteredHistory() []db.CallHistory {
	q := strings.ToLower(strings.TrimSpace(m.historySearch))
	res := make([]db.CallHistory, 0, len(m.history))
	for _, h := range m.history {
		isOk := h.GRPCStatus == "OK" || (len(h.GRPCStatus) >= 3 && h.GRPCStatus[0] == '2')
		switch m.historyFilter {
		case "ok":
			if !isOk {
				continue
			}
		case "err":
			if isOk {
				continue
			}
		case "project":
			if proj := m.selectedProject(); proj != nil && h.ProjectName != "" && h.ProjectName != proj.Name {
				continue
			}
		}
		if q != "" {
			match := strings.Contains(strings.ToLower(h.MethodName), q) ||
				strings.Contains(strings.ToLower(h.ServiceName), q) ||
				strings.Contains(strings.ToLower(h.ProjectName), q) ||
				strings.Contains(strings.ToLower(h.EnvironmentName), q) ||
				strings.Contains(strings.ToLower(h.GRPCStatus), q)
			if !match {
				continue
			}
		}
		res = append(res, h)
	}
	return res
}
