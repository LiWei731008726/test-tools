package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

// renderImportModal 绘制新建项目导入弹窗
func (m *WorkbenchModel) renderImportModal() {
	if !m.showImportModal {
		return
	}
	theme := ui.PageTheme()
	ui.Modal(&m.showImportModal, "新建项目", ui.ModalSpec{Width: 560}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if m.importError != "" {
				ui.Text(m.importError).FontSize(12).Color(theme.Danger)
			}
			ui.Text("项目名称").FontSize(12).Bold()
			ui.TextField(&m.importProjName, "项目名称", "例如: Order Service").FillWidth()

			ui.Text("版本号 (可选，留空自动使用毫秒时间戳)").FontSize(12).Bold()
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.TextField(&m.importVersion, "版本号", "例如: v1.0.0").Grow(1)
				if ui.Button("当前ms").Outline().Small().Clicked() {
					m.importVersion = strconv.FormatInt(time.Now().UnixMilli(), 10)
				}
			})

			ui.Text("项目类型").FontSize(12).Bold()
			projTypes := []string{"grpc", "restful", "soap"}
			if ui.Choice(&m.importProjectType, projTypes, func(t string) string {
				switch t {
				case "restful":
					return "RESTful (OpenAPI / Apifox)"
				case "soap":
					return "SOAP / WSDL"
				default:
					return "gRPC (Proto)"
				}
			}).FillWidth().Changed() {
				m.importFilePath = ""
				m.importFolderPath = ""
			}

			ui.Text("配置来源").FontSize(12).Bold()
			srcTypes := []string{"file", "url"}
			ui.Choice(&m.importSourceType, srcTypes, func(s string) string {
				if s == "url" {
					return "URL 地址导入"
				}
				return "本地文件 / 文件夹"
			}).FillWidth()

			if m.importSourceType == "file" {
				dropArea := ui.Column().
					FillWidth().
					Pad(14).
					Gap(8).
					Radius(6).
					Border(1, theme.Border).
					Background(theme.CardElevated).
					DropFiles(&m.importDrop).
					Children(func() {
						ui.Text("拖拽配置文件到此处，或点击下方按钮选择").FontSize(12).Muted()
						ui.Row().Gap(8).Children(func() {
							if ui.Button("选择文件").Outline().Small().Clicked() {
								if p, err := m.app.SelectFile(); err == nil && p != "" {
									m.importFilePath = p
									m.importFolderPath = ""
								}
							}
							if m.importProjectType == "grpc" {
								if ui.Button("选择文件夹").Outline().Small().Clicked() {
									if d, err := m.app.SelectDirectory(); err == nil && d != "" {
										m.importFolderPath = d
										m.importFilePath = ""
									}
								}
							}
						})
					})
				if m.importDrop.Over() {
					dropArea.Border(1, theme.Primary)
				}
				if _, paths := m.importDrop.Dropped(); len(paths) > 0 {
					isDir, _ := m.app.IsDirectory(paths[0])
					if isDir {
						m.importFolderPath = paths[0]
						m.importFilePath = ""
					} else {
						m.importFilePath = paths[0]
						m.importFolderPath = ""
					}
				}
				if m.importFilePath != "" {
					ui.Text("已选文件: " + m.importFilePath).FontSize(11).Color(theme.Primary).Ellipsis()
				}
				if m.importFolderPath != "" {
					ui.Text("已选文件夹: " + m.importFolderPath).FontSize(11).Color(theme.Primary).Ellipsis()
				}
			} else {
				ui.Text("配置文件 URL").FontSize(12).Bold()
				ui.TextField(&m.importURL, "配置 URL", "http://example.com/service.proto 或 ?wsdl / openapi.json").FillWidth()
			}
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.showImportModal = false
			}
			if ui.Button("立即创建").Primary().Loading(m.importLoading).Disabled(m.importLoading).Clicked() {
				m.submitImportProject()
			}
		})
	})
}

// renderUpdateModal 绘制更新项目弹窗
func (m *WorkbenchModel) renderUpdateModal() {
	if !m.showUpdateModal || m.selectedProject() == nil {
		return
	}
	theme := ui.PageTheme()
	proj := m.selectedProject()
	ui.Modal(&m.showUpdateModal, "更新项目 - "+proj.Name, ui.ModalSpec{Width: 540}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if m.updateError != "" {
				ui.Text(m.updateError).FontSize(12).Color(theme.Danger)
			}
			ui.Text("新版本号 (可选，留空自动使用毫秒时间戳)").FontSize(12).Bold()
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.TextField(&m.updateVersion, "新版本号", "例如: v1.1.0").Grow(1)
				if ui.Button("当前ms").Outline().Small().Clicked() {
					m.updateVersion = strconv.FormatInt(time.Now().UnixMilli(), 10)
				}
			})

			srcTypes := []string{"file", "url"}
			ui.Choice(&m.updateSourceType, srcTypes, func(s string) string {
				if s == "url" {
					return "URL 地址更新"
				}
				return "本地文件 / 文件夹"
			}).FillWidth()

			if m.updateSourceType == "file" {
				ui.Column().
					FillWidth().
					Pad(14).
					Gap(8).
					Radius(6).
					Border(1, theme.Border).
					Background(theme.CardElevated).
					DropFiles(&m.updateDrop).
					Children(func() {
						ui.Text("拖拽更新文件到此处，或点击下方按钮选择").FontSize(12).Muted()
						ui.Row().Gap(8).Children(func() {
							if ui.Button("选择文件").Outline().Small().Clicked() {
								if p, err := m.app.SelectFile(); err == nil && p != "" {
									m.updateFilePath = p
									m.updateFolderPath = ""
								}
							}
							if proj.ProjectType == "grpc" {
								if ui.Button("选择文件夹").Outline().Small().Clicked() {
									if d, err := m.app.SelectDirectory(); err == nil && d != "" {
										m.updateFolderPath = d
										m.updateFilePath = ""
									}
								}
							}
						})
					})
				if _, paths := m.updateDrop.Dropped(); len(paths) > 0 {
					isDir, _ := m.app.IsDirectory(paths[0])
					if isDir {
						m.updateFolderPath = paths[0]
						m.updateFilePath = ""
					} else {
						m.updateFilePath = paths[0]
						m.updateFolderPath = ""
					}
				}
				if m.updateFilePath != "" {
					ui.Text("已选文件: " + m.updateFilePath).FontSize(11).Color(theme.Primary).Ellipsis()
				}
				if m.updateFolderPath != "" {
					ui.Text("已选文件夹: " + m.updateFolderPath).FontSize(11).Color(theme.Primary).Ellipsis()
				}
			} else {
				ui.TextField(&m.updateURL, "更新 URL", "http://example.com/...").FillWidth()
			}
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.showUpdateModal = false
			}
			if ui.Button("确认更新").Primary().Loading(m.updateLoading).Disabled(m.updateLoading).Clicked() {
				m.submitUpdateProject()
			}
		})
	})
}

// renderEnvModal 绘制请求环境配置管理弹窗
func (m *WorkbenchModel) renderEnvModal() {
	if !m.showEnvModal {
		return
	}
	theme := ui.PageTheme()
	ui.Modal(&m.showEnvModal, "请求环境配置管理", ui.ModalSpec{Width: 760, Height: 520}, func() {
		ui.Row().Fill().Gap(12).Children(func() {
			// 左侧环境列表
			ui.Column().Width(220).FillHeight().Gap(8).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Children(func() {
					ui.Text("环境列表").FontSize(12).Bold().Grow(1)
					if ui.Button("+ 新建").Outline().XSmall().Clicked() {
						m.loadEnvDraft(nil)
					}
				})
				ui.Scroll().Grow(1).FillWidth().Scrollbars().Gap(4).Children(func() {
					for _, env := range m.envs {
						eCopy := env
						ui.KeyInt(int(eCopy.ID))
						row := ui.Row().
							FillWidth().
							Pad(8).
							Gap(6).
							Radius(6).
							Items(ui.Center).
							Border(1, theme.Border).
							Hover(ui.Look{}.Background(theme.Hover))
						if m.editingEnvID == eCopy.ID {
							row = row.Background(theme.Primary.WithAlpha(0.18))
						}
						if row.Hit(ui.ID(), "环境 "+eCopy.Name).Children(func() {
							ui.Column().Grow(1).Gap(2).Children(func() {
								ui.Text(eCopy.Name).FontSize(12).Bold().Ellipsis()
								ui.Text(fmt.Sprintf("%s:%d", eCopy.Host, eCopy.Port)).FontSize(11).Muted().Ellipsis()
							})
							if ui.Button("删").DangerOutline().XSmall().Clicked() {
								ui.After(func() {
									m.confirmOpen = true
									m.confirmTitle = "删除环境"
									m.confirmMessage = fmt.Sprintf("确定要删除环境「%s」吗？", eCopy.Name)
									m.confirmAction = func() {
										if err := m.app.DeleteEnvironment(eCopy.ID); err != nil {
											m.showToast(ui.ToastError, "删除环境失败: "+err.Error())
											return
										}
										m.envs, _ = m.app.GetEnvironments()
										if m.selectedEnvID == eCopy.ID {
											if len(m.envs) > 0 {
												m.selectEnv(m.envs[0].ID)
											} else {
												m.selectEnv(0)
											}
										}
										if m.editingEnvID == eCopy.ID {
											m.loadEnvDraft(nil)
										}
										m.showToast(ui.ToastSuccess, "环境已删除")
									}
								})
							}
						}).Clicked() {
							m.loadEnvDraft(&eCopy)
						}
					}
				})
			})

			// 右侧编辑表单
			ui.Scroll().Grow(1).FillHeight().Scrollbars().Gap(8).Pad(4).Children(func() {
				if m.envFormError != "" {
					ui.Text(m.envFormError).FontSize(12).Color(theme.Danger)
				}
				title := "新建环境配置"
				if m.editingEnvID > 0 {
					title = "修改环境参数"
				}
				ui.Text(title).FontSize(13).Bold()

				ui.Text("环境名称").FontSize(12).Muted()
				ui.TextField(&m.envFormName, "环境名称", "例如: Staging 环境").FillWidth()

				ui.Row().FillWidth().Gap(8).Children(func() {
					ui.Column().Grow(3).Gap(4).Children(func() {
						ui.Text("Host 主机").FontSize(12).Muted()
						ui.TextField(&m.envFormHost, "Host", "localhost 或域名").FillWidth()
					})
					ui.Column().Grow(1).Gap(4).Children(func() {
						ui.Text("Port 端口").FontSize(12).Muted()
						ui.TextField(&m.envFormPort, "Port", "50051").FillWidth()
					})
					ui.Column().Grow(1).Gap(4).Children(func() {
						ui.Text("超时 (秒)").FontSize(12).Muted()
						ui.TextField(&m.envFormTimeout, "超时秒数", "30").FillWidth()
					})
				})

				ui.Checkbox(&m.envFormTLS, "启用 TLS 连接安全加密 (自动跳过自签名证书验证)")

				if len(m.projects) > 0 {
					ui.Text("项目请求路径与端口覆盖 (可选)").FontSize(12).Bold()
					for _, p := range m.projects {
						projCopy := p
						draft, ok := m.envFormOverrides[projCopy.ID]
						if !ok {
							draft = &envOverrideDraft{}
							m.envFormOverrides[projCopy.ID] = draft
						}
						ui.KeyInt(int(projCopy.ID))
						ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
							ui.Text(projCopy.Name).FontSize(12).Width(120).Ellipsis()
							ui.TextField(&draft.Port, "覆盖端口", "端口").Width(80)
							ui.TextField(&draft.BasePath, "路径前缀", "/api/v1").Grow(1)
						})
					}
				}

				ui.Text("预设环境 Headers / Metadata (可选)").FontSize(12).Bold()
				for i := range m.envFormMetadata {
					idx := i
					ui.KeyInt(idx)
					ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
						ui.TextField(&m.envFormMetadata[idx].Key, "环境Key", "Key").Grow(1)
						ui.TextField(&m.envFormMetadata[idx].Value, "环境Value", "Value").Grow(1)
						if ui.Button("删").DangerOutline().XSmall().Clicked() {
							ui.After(func() {
								m.envFormMetadata = append(m.envFormMetadata[:idx], m.envFormMetadata[idx+1:]...)
							})
						}
					})
				}
				if ui.Button("+ 新增键值").Outline().XSmall().Clicked() {
					m.envFormMetadata = append(m.envFormMetadata, MetadataItem{Key: "", Value: "", Enabled: true})
				}
			})
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("关闭").Outline().Clicked() {
				m.showEnvModal = false
			}
			saveBtnText := "创建环境"
			if m.editingEnvID > 0 {
				saveBtnText = "保存修改"
			}
			if ui.Button(saveBtnText).Primary().Clicked() {
				m.saveEnvForm()
			}
		})
	})
}

// renderSaveExampleModal 绘制保存预设样例弹窗
func (m *WorkbenchModel) renderSaveExampleModal() {
	if !m.showSaveExampleModal {
		return
	}
	theme := ui.PageTheme()
	ui.Modal(&m.showSaveExampleModal, "保存当前参数为样例", ui.ModalSpec{Width: 460}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if len(m.examples) > 0 {
				modes := []string{"new", "overwrite"}
				if ui.Choice(&m.saveExampleMode, modes, func(mode string) string {
					if mode == "overwrite" {
						return "覆盖已有样例"
					}
					return "保存为新样例"
				}).FillWidth().Changed() {
					if m.saveExampleMode == "overwrite" && len(m.examples) > 0 {
						if m.overwriteExampleID == 0 {
							m.overwriteExampleID = m.examples[0].ID
						}
						for _, ex := range m.examples {
							if ex.ID == m.overwriteExampleID {
								m.saveExampleName = ex.Name
								break
							}
						}
					} else {
						m.saveExampleName = ""
					}
				}
				if m.saveExampleMode == "overwrite" {
					ids := make([]int64, len(m.examples))
					for i, ex := range m.examples {
						ids[i] = ex.ID
					}
					if ui.Select(&m.overwriteExampleID, ids, func(id int64) string {
						for _, ex := range m.examples {
							if ex.ID == id {
								return ex.Name
							}
						}
						return "选择样例"
					}).FillWidth().Changed() {
						for _, ex := range m.examples {
							if ex.ID == m.overwriteExampleID {
								m.saveExampleName = ex.Name
								break
							}
						}
					}
				}
			}

			ui.Text("样例别名").FontSize(12).Bold()
			ui.TextField(&m.saveExampleName, "样例别名", "如: 常规下单请求").FillWidth()

			if m.batchResult != nil {
				ui.Text(fmt.Sprintf("将同时保存当前批量结果快照（成功 %d / %d，QPS %.1f）",
					m.batchResult.SuccessCount, m.batchResult.CompletedCount, m.batchResult.QPS)).
					FontSize(11).Color(theme.Warning)
			}
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.showSaveExampleModal = false
			}
			if ui.Button("确认保存").Primary().Clicked() {
				m.submitSaveExample()
			}
		})
	})
}

// renderVersionsModal 绘制项目历史版本管理弹窗
func (m *WorkbenchModel) renderVersionsModal() {
	if !m.showVersionsModal || m.selectedProject() == nil {
		return
	}
	theme := ui.PageTheme()
	proj := m.selectedProject()
	ui.Modal(&m.showVersionsModal, "版本管理 - "+proj.Name, ui.ModalSpec{Width: 640, Height: 460}, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			if m.versionModalError != "" {
				ui.Text(m.versionModalError).FontSize(12).Color(theme.Danger)
			}
			ui.Scroll().Grow(1).FillWidth().Scrollbars().Gap(6).Children(func() {
				if len(m.projectVersions) == 0 {
					ui.Text("暂无版本记录").FontSize(12).Muted()
					return
				}
				for _, v := range m.projectVersions {
					vCopy := v
					ui.KeyInt(int(vCopy.ID))
					card := ui.Row().
						FillWidth().
						Pad(10).
						Gap(8).
						Radius(6).
						Items(ui.Center).
						Background(theme.CardElevated).
						Border(1, theme.Border)
					if vCopy.IsCurrent {
						card = card.Border(1, theme.Primary)
					}
					card.Children(func() {
						ui.Column().Grow(1).Gap(4).Children(func() {
							if m.editingVersionID == vCopy.ID {
								ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
									ui.TextField(&m.editingVersionTxt, "版本号", "输入新版本号").Grow(1)
									if ui.Button("保存").Primary().XSmall().Clicked() {
										trimmed := strings.TrimSpace(m.editingVersionTxt)
										if trimmed == "" {
											m.versionModalError = "版本号不能为空"
										} else if _, err := m.app.RenameProjectVersion(proj.ID, vCopy.ID, trimmed); err != nil {
											m.versionModalError = err.Error()
										} else {
											m.editingVersionID = 0
											m.versionModalError = ""
											m.projects, _ = m.app.GetProtoProjects()
											m.projectVersions, _ = m.app.GetProjectVersions(proj.ID)
										}
									}
									if ui.Button("取消").Outline().XSmall().Clicked() {
										m.editingVersionID = 0
									}
								})
							} else {
								ui.Row().Gap(6).Items(ui.Center).Children(func() {
									ui.Text(vCopy.Version).FontSize(13).Bold()
									if vCopy.IsCurrent {
										badgeChip("当前使用", theme.Primary.WithAlpha(0.18), theme.Primary)
									}
									if ui.Button("改名").Ghost().XSmall().Clicked() {
										m.editingVersionID = vCopy.ID
										m.editingVersionTxt = vCopy.Version
										m.versionModalError = ""
									}
								})
							}
							ui.Text(fmt.Sprintf("来源: %s · 文件数: %d · 接口数: %d · %s",
								vCopy.SourceType, vCopy.FileCount, vCopy.MethodCount, formatDateTime(vCopy.CreatedAt))).
								FontSize(11).Muted().Ellipsis()
						})

						if !vCopy.IsCurrent {
							if ui.Button("切换").Primary().XSmall().Clicked() {
								m.switchVersion(vCopy.ID)
							}
						}
						if ui.Button("导出").Outline().XSmall().Clicked() {
							m.exportVersionZip(vCopy)
						}
						if !vCopy.IsCurrent {
							if ui.Button("删").DangerOutline().XSmall().Clicked() {
								ui.After(func() {
									m.confirmOpen = true
									m.confirmTitle = "删除历史版本"
									m.confirmMessage = fmt.Sprintf("确定要删除历史版本「%s」吗？", vCopy.Version)
									m.confirmAction = func() {
										if err := m.app.DeleteProjectVersion(proj.ID, vCopy.ID); err != nil {
											m.versionModalError = err.Error()
											return
										}
										m.projectVersions, _ = m.app.GetProjectVersions(proj.ID)
										m.showToast(ui.ToastSuccess, "历史版本已删除")
									}
								})
							}
						}
					})
				}
			})
		})
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Children(func() {
			if ui.Button("关闭").Outline().Clicked() {
				m.showVersionsModal = false
			}
		})
	})
}

// renderConfirmModal 绘制全局统一确认弹窗
func (m *WorkbenchModel) renderConfirmModal() {
	if !m.confirmOpen {
		return
	}
	title := m.confirmTitle
	if title == "" {
		title = "确认操作"
	}
	ui.Modal(&m.confirmOpen, title, ui.ModalSpec{Width: 420}, func() {
		ui.Paragraph(m.confirmMessage, 4).FontSize(13)
	}, func() {
		ui.Row().FillWidth().Justify(ui.End).Gap(8).Children(func() {
			if ui.Button("取消").Outline().Clicked() {
				m.confirmOpen = false
			}
			if ui.Button("确认").Danger().Clicked() {
				act := m.confirmAction
				m.confirmOpen = false
				if act != nil {
					act()
				}
			}
		})
	})
}
