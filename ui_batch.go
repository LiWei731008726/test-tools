package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

// renderBatchResultPanel 绘制批量并发请求进度、KPI 统计与明细检查器
func (m *WorkbenchModel) renderBatchResultPanel() {
	theme := ui.PageTheme()

	// 1. 运行中进度态
	if m.batchRunning {
		total := 1
		completed := 0
		succ := 0
		fail := 0
		var elapsed int64
		if m.batchProgress != nil {
			if m.batchProgress.TotalRequests > 0 {
				total = m.batchProgress.TotalRequests
			}
			completed = m.batchProgress.CompletedCount
			succ = m.batchProgress.SuccessCount
			fail = m.batchProgress.FailureCount
			elapsed = m.batchProgress.ElapsedMS
		}
		fraction := float32(completed) / float32(total)
		if fraction > 1 {
			fraction = 1
		}
		pct := int(fraction * 100)

		ui.Column().Fill().Pad(24).Gap(12).Children(func() {
			ui.Column().FillWidth().Pad(16).Gap(12).Radius(8).Background(theme.CardElevated).Border(1, theme.Border).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner()
					ui.Text("正在执行并发批量请求...").FontSize(14).Bold().Grow(1)
					if ui.Button("停止执行").Danger().Small().Clicked() {
						m.cancelBatchInvoke()
					}
				})
				ui.Progress(fraction).FillWidth().Height(10)
				ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
					ui.Text(fmt.Sprintf("已完成 %d / %d (%d%%)", completed, total, pct)).FontSize(12).Bold()
					ui.Spacer()
					ui.Text(fmt.Sprintf("成功 %d", succ)).FontSize(12).Color(theme.Success)
					ui.Text(fmt.Sprintf("失败 %d", fail)).FontSize(12).Color(theme.Danger)
					ui.Text(fmt.Sprintf("耗时 %dms", elapsed)).FontSize(12).Muted()
				})
			})
		})
		return
	}

	// 2. 错误态
	if m.batchError != "" {
		ui.Column().Fill().Pad(16).Gap(12).Children(func() {
			ui.Column().FillWidth().Pad(12).Gap(8).Radius(6).Background(theme.Danger.WithAlpha(0.12)).Border(1, theme.Danger).Children(func() {
				ui.Text("批量请求执行失败").FontSize(13).Bold().Color(theme.Danger)
				ui.Paragraph(m.batchError, 0).FontSize(12)
				ui.Row().Gap(8).Children(func() {
					if ui.Button("修改配置").Outline().Small().Clicked() {
						m.showBatchModal = true
					}
					if ui.Button("重试").Primary().Small().Clicked() {
						m.startBatchInvoke()
					}
				})
			})
		})
		return
	}

	// 3. 空态
	if m.batchResult == nil {
		emptyPanel(
			"并发批量请求",
			"配置总请求数、并发协程数与动态变量 ({{uuid}}、{{seq}}、{{timestamp}})，模拟高并发调用并查看分位数延迟与单条明细。",
			"配置并开始批量请求",
			func() {
				m.batchModalError = ""
				m.showBatchModal = true
			},
		)
		return
	}

	// 4. 结果展示态
	res := m.batchResult
	successRate := 0.0
	if res.CompletedCount > 0 {
		successRate = float64(res.SuccessCount) / float64(res.CompletedCount) * 100.0
	}

	ui.Column().Fill().Pad(10).Gap(10).Children(func() {
		// 顶部操作栏
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if res.Cancelled {
				statusBadge("已手动中断")
			} else if res.FailureCount == 0 {
				statusBadge("OK")
			} else {
				statusBadge(fmt.Sprintf("存在失败 (%d)", res.FailureCount))
			}
			ui.Text(fmt.Sprintf("共执行 %d / %d 次", res.CompletedCount, res.TotalRequests)).FontSize(12).Muted()
			ui.Spacer()
			if ui.Button("保存样例").Outline().XSmall().Clicked() {
				m.openSaveExampleModal()
			}
			if ui.Button("重新配置").Outline().XSmall().Clicked() {
				m.batchModalError = ""
				m.showBatchModal = true
			}
			if ui.Button("再次执行").Primary().XSmall().Clicked() {
				m.startBatchInvoke()
			}
		})

		// KPI 4 宫格
		ui.Row().FillWidth().Gap(8).Children(func() {
			rateColor := theme.Success
			if res.FailureCount > 0 {
				rateColor = theme.Warning
			}
			kpiCard("成功率", fmt.Sprintf("%.1f%%", successRate), fmt.Sprintf("成功 %d · 失败 %d", res.SuccessCount, res.FailureCount), rateColor)
			kpiCard("吞吐量 (QPS)", fmt.Sprintf("%.1f", res.QPS), fmt.Sprintf("总耗时 %d ms", res.TotalElapsedMS), theme.Primary)
			kpiCard("平均耗时", fmt.Sprintf("%.1f ms", res.AvgMS), fmt.Sprintf("Min %d · Max %d ms", res.MinMS, res.MaxMS), theme.Foreground)
			kpiCard("P95 / P99", fmt.Sprintf("%d / %d ms", res.P95MS, res.P99MS), fmt.Sprintf("P50 %d ms", res.P50MS), theme.Info)
		})

		// 状态码分布
		if len(res.StatusCounts) > 0 {
			keys := make([]string, 0, len(res.StatusCounts))
			for k := range res.StatusCounts {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			ui.Flow().FillWidth().Gap(6).Children(func() {
				for _, st := range keys {
					cnt := res.StatusCounts[st]
					ui.Key("dist:" + st)
					isOk := st == "OK" || (len(st) >= 3 && st[0] == '2')
					fg := theme.Danger
					if isOk {
						fg = theme.Success
					}
					badgeChip(fmt.Sprintf("%s × %d", st, cnt), fg.WithAlpha(0.16), fg)
				}
			})
		}

		// 筛选条
		filters := []string{"all", "success", "failure"}
		ui.Choice(&m.batchFilter, filters, func(f string) string {
			switch f {
			case "success":
				return fmt.Sprintf("成功 (%d)", res.SuccessCount)
			case "failure":
				return fmt.Sprintf("失败 (%d)", res.FailureCount)
			default:
				return fmt.Sprintf("全部 (%d)", len(res.Items))
			}
		}).Width(280)

		// 明细列表与选中项详情
		filtered := make([]BatchCallItem, 0, len(res.Items))
		var activeItem *BatchCallItem
		for i := range res.Items {
			it := res.Items[i]
			if m.batchFilter == "success" && !it.Success {
				continue
			}
			if m.batchFilter == "failure" && it.Success {
				continue
			}
			filtered = append(filtered, it)
			if it.Index == m.batchSelectedIndex {
				copied := it
				activeItem = &copied
			}
		}
		if activeItem == nil && len(filtered) > 0 {
			copied := filtered[0]
			activeItem = &copied
			m.batchSelectedIndex = copied.Index
		}

		ui.Column().Grow(1).FillWidth().Children(func() {
			listRatio := m.batchListSplit.Ratio
			if listRatio <= 0.15 || listRatio >= 0.85 {
				listRatio = 0.45
			}
			listH := listRatio * 100
			if activeItem == nil {
				listH = 100
			}

			ui.Scroll().HeightPercent(listH).FillWidth().Scrollbars().Gap(4).Border(1, theme.Border).Radius(6).Pad(6).Children(func() {
				if len(filtered) == 0 {
					ui.Text("当前筛选下无请求记录").FontSize(12).Muted().Pad(8)
					return
				}
				for _, item := range filtered {
					itCopy := item
					isSel := activeItem != nil && activeItem.Index == itCopy.Index
					ui.KeyInt(itCopy.Index)
					row := ui.Row().
						FillWidth().
						PadX(8).
						PadY(5).
						Gap(8).
						Radius(5).
						Items(ui.Center).
						Hover(ui.Look{}.Background(theme.Hover))
					if isSel {
						row = row.Background(theme.Primary.WithAlpha(0.14))
					}
					preview := itCopy.ErrorMessage
					if preview == "" {
						preview = strings.ReplaceAll(itCopy.ResponseJSON, "\n", " ")
					}
					if preview == "" {
						preview = "(empty)"
					}
					if row.Hit(ui.ID(), fmt.Sprintf("请求 #%d", itCopy.Index)).Children(func() {
						if isSel {
							ui.Column().Width(3).Height(16).Radius(2).Background(theme.Primary)
						}
						ui.Text(fmt.Sprintf("#%d", itCopy.Index)).FontSize(12).Bold().Width(40)
						statusBadge(itCopy.Status)
						ui.Text(preview).FontSize(12).Muted().Ellipsis().Grow(1)
						ui.Text(fmt.Sprintf("%dms", itCopy.ElapsedMS)).FontSize(11).Muted()
					}).Clicked() {
						m.batchSelectedIndex = itCopy.Index
					}
				}
			})

			if activeItem != nil {
				ui.Splitter(&m.batchListSplit).Mins(100, 120).SplitterThickness(1).Label("调整批量明细与详情高度")
				ui.Column().Grow(1).FillWidth().Pad(8).Gap(6).Background(theme.CardElevated).Border(1, theme.Border).Radius(8).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(fmt.Sprintf("请求 #%d", activeItem.Index)).FontSize(12).Bold()
						statusBadge(activeItem.Status)
						badgeChip(fmt.Sprintf("%dms", activeItem.ElapsedMS), theme.Muted, theme.MutedForeground)
						if activeItem.StartedAt != "" {
							ui.Text(activeItem.StartedAt).FontSize(11).Muted()
						}
						ui.Spacer()
						if ui.Button("复制结果").Ghost().XSmall().Clicked() {
							txt := activeItem.ErrorMessage
							if txt == "" {
								txt = activeItem.ResponseJSON
							}
							m.copyText(txt, "明细结果")
						}
					})
					detailText := activeItem.ResponseJSON
					if pretty, pErr := formatJSONPretty(detailText); pErr == nil {
						detailText = pretty
					}
					if activeItem.ErrorMessage != "" {
						detailText = "ERROR: " + activeItem.ErrorMessage + "\n\n" + detailText
					}
					projType := ""
					if proj := m.selectedProject(); proj != nil {
						projType = proj.ProjectType
					}
					detailLang := detectCodeLanguage(projType, activeItem.ResponseJSON)
					if m.batchDetailEditor != nil {
						m.batchDetailEditor.SyncReadOnly(detailText)
						m.batchDetailEditor.Render("单条结果详情", detailLang, "", m.codeWrap, theme.Primary).Grow(1).FillWidth()
					} else {
						ui.TextArea(&detailText, "单条结果详情", "").Mono().ReadOnly(true).Grow(1).FillWidth()
					}
				})
			}
		})
	})
}

// renderBatchConfigModal 绘制批量并发请求配置弹窗
func (m *WorkbenchModel) renderBatchConfigModal() {
	if !m.showBatchModal {
		return
	}
	theme := ui.PageTheme()
	ui.Modal(&m.showBatchModal, "批量并发请求配置", ui.ModalSpec{Width: 520}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if m.batchModalError != "" {
				ui.Text(m.batchModalError).FontSize(12).Color(theme.Danger)
			}
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text("总请求数 (1-1000)").FontSize(12).Bold().Grow(1)
				for _, preset := range []int{5, 10, 20, 50, 100} {
					p := preset
					ui.KeyInt(p)
					if ui.Button(strconv.Itoa(p)).Outline().XSmall().Clicked() {
						m.batchTotalInput = strconv.Itoa(p)
					}
				}
			})
			ui.TextField(&m.batchTotalInput, "总请求数", "20").FillWidth()

			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text("并发协程数 (1-200)").FontSize(12).Bold().Grow(1)
				for _, preset := range []int{2, 5, 10, 20, 50} {
					p := preset
					ui.KeyInt(p)
					if ui.Button(strconv.Itoa(p)).Outline().XSmall().Clicked() {
						m.batchConcInput = strconv.Itoa(p)
					}
				}
			})
			ui.TextField(&m.batchConcInput, "并发协程数", "5").FillWidth()

			ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
				ui.Column().Grow(1).Gap(4).Children(func() {
					ui.Text("Worker 间隔 (ms)").FontSize(12).Bold()
					ui.TextField(&m.batchDelayInput, "Worker 间隔", "0").FillWidth()
				})
				ui.Column().Grow(1).Gap(4).Children(func() {
					ui.Checkbox(&m.batchSaveHistory, "写入调用历史记录")
				})
			})

			ui.Paragraph("支持在请求体、Headers/Metadata 中使用动态变量：{{uuid}}、{{seq}} / {{index}}、{{timestamp}} 及当前环境预设变量。", 2).FontSize(11).Muted()
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.showBatchModal = false
			}
			if ui.Button("开始执行").Primary().Clicked() {
				m.startBatchInvoke()
			}
		})
	})
}
