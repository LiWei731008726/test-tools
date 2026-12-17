package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"grpc-workbench/internal/db"

	"github.com/vivaui/viva/ui"
)

// renderLeftSidebar 绘制左侧项目、版本、接口树与预设样例边栏
func (m *WorkbenchModel) renderLeftSidebar() {
	proj := m.selectedProject()

	ui.Column().Fill().Pad(10).Gap(8).Children(func() {
		// 1. 项目选择行 + 更新/导出/删除
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			if len(m.projects) > 0 {
				projIDs := make([]int64, len(m.projects))
				for i, p := range m.projects {
					projIDs[i] = p.ID
				}
				pid := m.selectedProjectID
				if ui.Select(&pid, projIDs, func(id int64) string {
					for _, p := range m.projects {
						if p.ID == id {
							tag := "gRPC"
							switch p.ProjectType {
							case "restful":
								tag = "REST"
							case "soap":
								tag = "SOAP"
							}
							return fmt.Sprintf("[%s] %s", tag, p.Name)
						}
					}
					return "选择项目"
				}).Grow(1).Changed() {
					m.selectProject(pid)
				}
			} else {
				ui.Text("请新建项目").FontSize(12).Muted().Grow(1)
			}

			if proj != nil {
				if ui.Button("更新").Ghost().XSmall().Tooltip("更新当前项目接口定义").Clicked() {
					m.openUpdateModal()
				}
				if ui.Button("导出").Ghost().XSmall().Tooltip("导出当前项目 ZIP").Clicked() {
					m.exportProjectZip()
				}
				if quietDeleteButton("删除").Tooltip("删除当前项目").Clicked() {
					targetProj := *proj
					m.confirmOpen = true
					m.confirmTitle = "删除项目"
					m.confirmMessage = fmt.Sprintf("确定要删除项目「%s」及其所有版本、样例和历史吗？", targetProj.Name)
					m.confirmAction = func() {
						if err := m.app.DeleteProtoProject(targetProj.ID); err != nil {
							m.showToast(ui.ToastError, "删除失败: "+err.Error())
							return
						}
						m.projects, _ = m.app.GetProtoProjects()
						if len(m.projects) > 0 {
							m.selectProject(m.projects[0].ID)
						} else {
							m.selectProject(0)
						}
						m.showToast(ui.ToastSuccess, "项目已删除")
					}
				}
			}
		})

		// 2. 项目版本快速切换行
		if proj != nil {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				protocolBadge(proj.ProjectType)
				ui.Text("版本").FontSize(11).Muted()
				if len(m.projectVersions) > 0 {
					verIDs := make([]int64, len(m.projectVersions))
					for i, v := range m.projectVersions {
						verIDs[i] = v.ID
					}
					vid := m.selectedVersionID
					if ui.Select(&vid, verIDs, func(id int64) string {
						for _, v := range m.projectVersions {
							if v.ID == id {
								if v.IsCurrent {
									return v.Version + " (当前)"
								}
								return v.Version
							}
						}
						return "默认版本"
					}).Grow(1).XSmall().Changed() {
						m.switchVersion(vid)
					}
				} else {
					verLabel := proj.CurrentVersion
					if verLabel == "" {
						verLabel = "默认版本"
					}
					ui.Text(verLabel).FontSize(12).Grow(1).Ellipsis()
				}
				if ui.Button("管理").Outline().XSmall().Clicked() {
					m.versionModalError = ""
					m.editingVersionID = 0
					m.showVersionsModal = true
				}
			})

			// 3. 接口 / 预设样例 切换
			tabs := []string{"api", "examples"}
			ui.Choice(&m.sidebarTab, tabs, func(tab string) string {
				if tab == "examples" {
					return fmt.Sprintf("预设样例 (%d)", len(m.projectExamples))
				}
				return fmt.Sprintf("接口 (%d)", len(m.methods))
			}).FillWidth()

			if m.sidebarTab == "examples" {
				ui.Row().FillWidth().Gap(6).Children(func() {
					if ui.Button("导入样例").Outline().XSmall().Grow(1).Clicked() {
						m.importProjectExamplesFile(proj.ID)
					}
					if ui.Button("导出样例").Outline().XSmall().Grow(1).Clicked() {
						m.exportProjectExamplesFile(proj)
					}
				})
			}
		}

		// 4. 搜索框与全部折叠/展开
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			searchBox := ui.TextField(&m.searchQuery, "搜索接口", "搜索服务/接口 (Ctrl+K)").Grow(1)
			if m.searchFocusTarget == "sidebar_search" {
				searchBox.RequestFocus()
				m.searchFocusTarget = ""
			}
			if m.searchQuery != "" {
				if ui.Button("清空").Ghost().XSmall().Clicked() {
					m.searchQuery = ""
				}
			}

			if m.sidebarTab == "api" && proj != nil && len(m.methods) > 0 {
				if ui.Button("折叠/展开").Ghost().XSmall().Clicked() {
					m.toggleAllPackages()
				}
			}
		})

		// 5. 接口树或预设样例列表
		ui.Scroll().Grow(1).FillWidth().Scrollbars().Gap(4).Children(func() {
			if proj == nil {
				ui.Text("请在顶部新建或选择项目").FontSize(12).Muted().PadY(16)
				return
			}
			if m.sidebarTab == "api" {
				m.renderMethodTree(proj)
			} else {
				m.renderProjectExamplesList()
			}
		})
	})
}

func (m *WorkbenchModel) toggleAllPackages() {
	anyCollapsed := false
	for _, v := range m.collapsedPkgs {
		if v {
			anyCollapsed = true
			break
		}
	}
	for _, method := range m.methods {
		pkg := method.PackageName
		if pkg == "" {
			pkg = "default"
		}
		m.collapsedPkgs[pkg] = !anyCollapsed
		m.collapsedSvcs[pkg+"::"+method.ServiceName] = !anyCollapsed
	}
}

func (m *WorkbenchModel) renderMethodTree(proj *db.ProtoProject) {
	theme := ui.PageTheme()
	groups := m.buildFilteredTree()
	if len(groups) == 0 {
		ui.Text("没有找到匹配的接口").FontSize(12).Muted().PadY(12)
		return
	}

	isSearching := strings.TrimSpace(m.searchQuery) != ""

	for _, pg := range groups {
		pkgName := pg.Package
		pkgCollapsed := !isSearching && m.collapsedPkgs[pkgName]

		ui.Key("pkg:" + pkgName)
		pkgRow := ui.Row().
			FillWidth().
			PadX(6).
			PadY(5).
			Gap(6).
			Radius(4).
			Items(ui.Center).
			Hover(ui.Look{}.Background(theme.Hover)).
			Hit(ui.ID(), "包 "+pkgName).
			Children(func() {
				arrow := "▾"
				if pkgCollapsed {
					arrow = "▸"
				}
				ui.Text(arrow).FontSize(11).Muted()
				ui.Text(pkgName).FontSize(12).Bold().Ellipsis().Grow(1)
			})
		if pkgRow.Clicked() {
			m.collapsedPkgs[pkgName] = !m.collapsedPkgs[pkgName]
		}

		if pkgCollapsed {
			continue
		}

		for _, sg := range pg.Services {
			svcKey := pkgName + "::" + sg.Service
			svcCollapsed := !isSearching && m.collapsedSvcs[svcKey]

			ui.Key("svc:" + svcKey)
			svcRow := ui.Row().
				FillWidth().
				PadLeft(16).
				PadRight(6).
				PadY(4).
				Gap(6).
				Radius(4).
				Items(ui.Center).
				Hover(ui.Look{}.Background(theme.Hover)).
				Hit(ui.ID(), "服务 "+sg.Service).
				Children(func() {
					arrow := "▾"
					if svcCollapsed {
						arrow = "▸"
					}
					ui.Text(arrow).FontSize(11).Muted()
					ui.Text(sg.Service).FontSize(12).Ellipsis().Grow(1)
					ui.Text(fmt.Sprintf("%d", len(sg.Methods))).FontSize(11).Muted()
				})
			if svcRow.Clicked() {
				m.collapsedSvcs[svcKey] = !m.collapsedSvcs[svcKey]
			}

			if svcCollapsed {
				continue
			}

			for _, method := range sg.Methods {
				methodCopy := method
				isActive := m.selectedMethodID == methodCopy.ID && m.selectedExampleID == 0

				ui.KeyInt(int(methodCopy.ID))
				rowLook := ui.Row().
					FillWidth().
					PadRight(6).
					PadY(5).
					Gap(6).
					Radius(6).
					Items(ui.Center).
					Hover(ui.Look{}.Background(theme.Hover))
				if isActive {
					rowLook = rowLook.Background(theme.Primary.WithAlpha(0.14))
				}

				mRow := rowLook.Hit(ui.ID(), methodCopy.MethodName).Children(func() {
					if isActive {
						ui.Column().Width(3).Height(16).Radius(2).Background(theme.Primary)
						ui.Row().Width(17)
					} else {
						ui.Row().Width(26)
					}
					switch proj.ProjectType {
					case "restful":
						verb, path := splitRestMethodName(methodCopy.MethodName)
						httpMethodBadge(verb)
						ui.Text(path).FontSize(12).Ellipsis().Grow(1)
					case "soap":
						ver := "1.1"
						if methodCopy.RequestType == "soap12" {
							ver = "1.2"
						}
						httpMethodBadge(ver)
						ui.Text(methodCopy.MethodName).FontSize(12).Ellipsis().Grow(1)
					default:
						txt := ui.Text(methodCopy.MethodName).FontSize(12).Ellipsis().Grow(1)
						if isActive {
							txt.Bold().Color(theme.Foreground)
						}
					}
				})
				if mRow.Clicked() {
					m.selectMethod(methodCopy.ID)
				}

				// 展示该接口关联的预设样例
				for _, ex := range m.projectExamples {
					if ex.MethodID != methodCopy.ID {
						continue
					}
					exCopy := ex
					isExActive := m.selectedExampleID == exCopy.ID
					ui.KeyInt(int(exCopy.ID))
					exRow := ui.Row().
						FillWidth().
						PadRight(6).
						PadY(4).
						Gap(6).
						Radius(5).
						Items(ui.Center).
						Hover(ui.Look{}.Background(theme.Hover))
					if isExActive {
						exRow = exRow.Background(theme.Primary.WithAlpha(0.12))
					}
					clicked := exRow.Hit(ui.ID(), "样例 "+exCopy.Name).Children(func() {
						if isExActive {
							ui.Column().Width(3).Height(14).Radius(2).Background(theme.Primary)
							ui.Row().Width(29)
						} else {
							ui.Row().Width(38)
						}
						ui.Text("•").FontSize(11).Color(theme.Primary)
						exTxt := ui.Text(exCopy.Name).FontSize(11).Ellipsis().Grow(1)
						if isExActive {
							exTxt.Bold().Color(theme.Foreground)
						} else {
							exTxt.Muted()
						}
						if exCopy.BatchResultJSON != "" {
							badgeChip("批量", theme.Warning.WithAlpha(0.18), theme.Warning)
						}
					}).Clicked()
					if clicked {
						m.loadExample(exCopy)
					}
				}
			}
		}
	}
}

func (m *WorkbenchModel) renderProjectExamplesList() {
	theme := ui.PageTheme()
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	count := 0
	for _, ex := range m.projectExamples {
		if q != "" && !strings.Contains(strings.ToLower(ex.Name), q) {
			continue
		}
		count++
		exCopy := ex
		isExActive := m.selectedExampleID == exCopy.ID
		methodDesc := "未知接口"
		for _, md := range m.methods {
			if md.ID == exCopy.MethodID {
				methodDesc = md.ServiceName + " · " + md.MethodName
				break
			}
		}

		ui.KeyInt(int(exCopy.ID))
		card := ui.Row().
			FillWidth().
			Pad(8).
			Gap(6).
			Radius(6).
			Items(ui.Center).
			Background(theme.CardElevated).
			Hover(ui.Look{}.Background(theme.Hover))
		if isExActive {
			card = card.Background(theme.Primary.WithAlpha(0.14))
		}
		rowHit := card.Hit(ui.ID(), "样例卡片 "+exCopy.Name).Children(func() {
			if isExActive {
				ui.Column().Width(3).Height(26).Radius(2).Background(theme.Primary)
			}
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Row().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(exCopy.Name).FontSize(12).Bold().Ellipsis()
					if exCopy.BatchResultJSON != "" {
						badgeChip("批量", theme.Warning.WithAlpha(0.18), theme.Warning)
					}
				})
				ui.Text(methodDesc).FontSize(11).Muted().Ellipsis()
			})
			if quietDeleteButton("删").Clicked() {
				ui.After(func() {
					m.confirmDeleteExample(exCopy)
				})
			}
		})
		if rowHit.Clicked() {
			m.loadExample(exCopy)
		}
	}
	if count == 0 {
		ui.Text("没有匹配的预设样例").FontSize(12).Muted().PadY(12)
	}
}

func (m *WorkbenchModel) confirmDeleteExample(ex db.RequestExample) {
	m.confirmOpen = true
	m.confirmTitle = "删除样例"
	m.confirmMessage = fmt.Sprintf("确定要删除预设样例「%s」吗？", ex.Name)
	m.confirmAction = func() {
		if err := m.app.DeleteExample(ex.ID); err != nil {
			m.showToast(ui.ToastError, "删除样例失败: "+err.Error())
			return
		}
		if m.selectedExampleID == ex.ID {
			m.selectedExampleID = 0
		}
		if m.selectedMethodID > 0 {
			m.examples, _ = m.app.GetExamples(m.selectedMethodID)
		}
		if m.selectedProjectID > 0 {
			m.projectExamples, _ = m.app.GetProjectExamples(m.selectedProjectID)
		}
		m.showToast(ui.ToastSuccess, "样例已删除")
	}
}

func (m *WorkbenchModel) importProjectExamplesFile(projectID int64) {
	path, err := m.app.SelectFile()
	if err != nil || path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		m.showToast(ui.ToastError, "读取样例文件失败: "+err.Error())
		return
	}
	cnt, err := m.app.ImportProjectExamples(projectID, string(data))
	if err != nil {
		m.showToast(ui.ToastError, "导入样例失败: "+err.Error())
		return
	}
	m.projectExamples, _ = m.app.GetProjectExamples(projectID)
	if m.selectedMethodID > 0 {
		m.examples, _ = m.app.GetExamples(m.selectedMethodID)
	}
	m.showToast(ui.ToastSuccess, fmt.Sprintf("成功导入 %d 条样例", cnt))
}

func (m *WorkbenchModel) exportProjectExamplesFile(proj *db.ProtoProject) {
	jsonStr, err := m.app.ExportProjectExamples(proj.ID)
	if err != nil {
		m.showToast(ui.ToastError, "导出样例失败: "+err.Error())
		return
	}
	var pretty []byte
	var raw interface{}
	if err := json.Unmarshal([]byte(jsonStr), &raw); err == nil {
		pretty, _ = json.MarshalIndent(raw, "", "  ")
	} else {
		pretty = []byte(jsonStr)
	}
	savePath, err := m.app.SaveFile(proj.Name+"-examples.json", base64.StdEncoding.EncodeToString(pretty))
	if err != nil {
		m.showToast(ui.ToastError, "写入文件失败: "+err.Error())
		return
	}
	if savePath != "" {
		m.showToast(ui.ToastSuccess, "样例已导出")
	}
}
