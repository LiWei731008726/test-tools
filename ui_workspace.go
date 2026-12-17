package main

import (
	"fmt"
	"strings"

	"grpc-workbench/internal/db"

	"github.com/vivaui/viva/ui"
)

// renderWorkspace 绘制中央工作区（未选接口欢迎态 / 已选接口的请求-响应调试双栏）
func (m *WorkbenchModel) renderWorkspace() {
	proj := m.selectedProject()
	method := m.selectedMethod()

	if proj == nil || method == nil {
		emptyPanel(
			"欢迎使用 Proto API Workbench",
			"支持 gRPC、RESTful (OpenAPI / Apifox / SoapUI) 与 SOAP / WSDL 的纯原生 GPU 工作台。请在左侧选择项目和接口，或新建项目开始调试。",
			"新建项目",
			func() { m.openImportModal() },
		)
		return
	}

	ui.Column().Fill().Children(func() {
		// 1. 接口信息与核心操作栏
		m.renderWorkspaceHeader(proj, method)

		// 2. 左右分栏（请求面板 | 响应与批量结果面板）
		ui.Row().Grow(1).FillWidth().Children(func() {
			ratio := m.centerSplit.Ratio
			if ratio <= 0.15 || ratio >= 0.85 {
				ratio = 0.50
			}
			ui.Column().WidthPercent(ratio * 100).FillHeight().Children(func() {
				m.renderRequestPanel(proj, method)
			})
			ui.Splitter(&m.centerSplit).Mins(280, 280).SplitterThickness(1).Label("调整请求与响应面板比例")
			ui.Column().Grow(1).FillHeight().Children(func() {
				m.renderResponsePanel(proj)
			})
		})
	})
}

func (m *WorkbenchModel) renderWorkspaceHeader(proj *db.ProtoProject, method *db.RPCMethod) {
	theme := ui.PageTheme()
	env := m.selectedEnv()
	var override *db.ProjectEnvConfig
	if env != nil {
		if ov, ok := m.projectOverrides[env.ID]; ok {
			override = &ov
		}
	}
	isHTTP := proj.ProjectType == "restful" || proj.ProjectType == "soap"
	targetURL := formatTargetEndpoint(env, override, isHTTP)

	var fullPath string
	switch proj.ProjectType {
	case "restful":
		fullPath = method.ServiceName + " " + method.MethodName
	case "soap":
		fullPath = method.ServiceName + "#" + method.MethodName
	default:
		fullPath = method.PackageName + "." + method.ServiceName + "/" + method.MethodName
	}

	ui.Column().FillWidth().Children(func() {
		ui.Row().
			FillWidth().
			PadX(14).
			PadY(10).
			Gap(10).
			Items(ui.Center).
			Background(theme.Card).
			Children(func() {
				ui.Column().Grow(1).Gap(4).Children(func() {
					// 路径、目标环境与当前样例胶囊
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						svcLabel := method.PackageName + "." + method.ServiceName
						if isHTTP {
							svcLabel = method.ServiceName
						}
						if ui.Button(svcLabel).Ghost().XSmall().Tooltip("点击复制完整接口路径: " + fullPath).Clicked() {
							m.copyText(fullPath, "接口路径")
						}
						if env != nil {
							envText := targetURL
							if env.TLSEnabled {
								envText = "[TLS] " + envText
							}
							if ui.Button(envText).Outline().XSmall().Tooltip("点击配置环境").Clicked() {
								m.openEnvModal(env)
							}
						}
						if ex := m.selectedExample(); ex != nil {
							exText := "样例: " + ex.Name
							if m.isExampleDirty() {
								exText += " *"
							}
							badgeChip(exText, theme.Info.WithAlpha(0.16), theme.Info)
							if ui.Button("脱离").Ghost().XSmall().Clicked() {
								m.selectedExampleID = 0
							}
						}
					})

					// 接口主名称与类型徽章
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						switch proj.ProjectType {
						case "restful":
							verb, path := splitRestMethodName(method.MethodName)
							httpMethodBadge(verb)
							ui.Text(path).FontSize(16).Bold().Ellipsis()
						case "soap":
							verLabel := "SOAP 1.1"
							if m.soapVersion == "soap12" {
								verLabel = "SOAP 1.2"
							}
							httpMethodBadge(verLabel)
							ui.Text(method.MethodName).FontSize(16).Bold().Ellipsis()
						default:
							ui.Text(method.MethodName).FontSize(16).Bold().Ellipsis()
							streamLabel := "Unary"
							if method.ClientStreaming && method.ServerStreaming {
								streamLabel = "Bidi Stream"
							} else if method.ClientStreaming {
								streamLabel = "Client Stream"
							} else if method.ServerStreaming {
								streamLabel = "Server Stream"
							}
							badgeChip(streamLabel, theme.Muted, theme.MutedForeground)
						}
					})
				})

				// 右侧操作按钮
				saveLabel := "保存样例"
				if m.isExampleDirty() {
					saveLabel = "更新样例"
				}
				if ui.Button(saveLabel).Outline().Small().Clicked() {
					m.openSaveExampleModal()
				}

				sendBtn := ui.Button("发送请求").Primary().Small().Loading(m.reqLoading).Disabled(m.reqLoading || m.batchRunning)
				if sendBtn.Clicked() {
					m.invokeCurrent()
				}

				batchLabel := "批量请求"
				if m.batchRunning && m.batchProgress != nil {
					batchLabel = fmt.Sprintf("批量 %d/%d", m.batchProgress.CompletedCount, m.batchProgress.TotalRequests)
				}
				if ui.Button(batchLabel).Secondary().Small().Disabled(m.reqLoading).Clicked() {
					if m.batchRunning {
						m.activeRespTab = "batch"
					} else {
						m.batchModalError = ""
						m.showBatchModal = true
					}
				}
			})
		hairlineH()
	})
}

func (m *WorkbenchModel) renderRequestPanel(proj *db.ProtoProject, method *db.RPCMethod) {
	theme := ui.PageTheme()
	envPairs := []MetadataItem(nil)
	if env := m.selectedEnv(); env != nil {
		envPairs = parseEnvMetadataPairs(env.MetadataJSON)
	}
	headerCount := countEffectiveHeaders(envPairs, m.metadataItems)
	headerTitle := "Metadata"
	if proj.ProjectType == "restful" || proj.ProjectType == "soap" {
		headerTitle = "Headers"
	}

	ui.Column().Fill().Background(theme.Background).Children(func() {
		// 标签栏
		reqTabs := []string{"request", "metadata", "examples"}
		ui.Row().FillWidth().PadX(10).PadY(6).Background(theme.Card).Children(func() {
			ui.Tabs(&m.activeReqTab, reqTabs, func(tab string) string {
				switch tab {
				case "metadata":
					return fmt.Sprintf("%s (%d)", headerTitle, headerCount)
				case "examples":
					return fmt.Sprintf("预设样例 (%d)", len(m.examples))
				default:
					return "请求参数"
				}
			}).Line()
		})
		hairlineH()

		switch m.activeReqTab {
		case "request":
			m.renderRequestBodyTab(proj, method)
		case "metadata":
			m.renderMetadataTab(proj, envPairs)
		case "examples":
			m.renderMethodExamplesTab()
		}
	})
}

func (m *WorkbenchModel) renderRequestBodyTab(proj *db.ProtoProject, method *db.RPCMethod) {
	theme := ui.PageTheme()

	// 预先同步编辑器内容，保证工具栏 JSON 状态校验与操作读取到最新文本
	if m.reqCodeEditor != nil && (proj.ProjectType != "restful" || m.restPayloadType == "json") {
		m.reqCodeEditor.SyncTwoWay(&m.requestBody)
	}
	lang := detectCodeLanguage(proj.ProjectType, m.requestBody)

	// 次级工具栏
	ui.Row().FillWidth().PadX(10).PadY(6).Gap(6).Items(ui.Center).Background(theme.CardElevated).Children(func() {
		if proj.ProjectType == "restful" {
			types := []string{"json", "form-data", "file"}
			if ui.Select(&m.restPayloadType, types, func(t string) string {
				switch t {
				case "form-data":
					return "Form Data"
				case "file":
					return "Multipart File"
				default:
					return "JSON"
				}
			}).Width(130).XSmall().Changed() {
				if m.restPayloadType == "json" {
					if strings.TrimSpace(m.requestBody) == "" || strings.HasPrefix(strings.TrimSpace(m.requestBody), "[") {
						m.requestBody = "{\n  \n}"
					}
				} else {
					m.formItems = parseRestFormItems(m.requestBody, m.restPayloadType)
				}
			}
		}

		if proj.ProjectType == "soap" {
			vers := []string{"soap11", "soap12"}
			ui.Select(&m.soapVersion, vers, func(v string) string {
				if v == "soap12" {
					return "SOAP 1.2"
				}
				return "SOAP 1.1"
			}).Width(105).XSmall()
			ui.TextField(&m.soapAction, "SOAPAction", "SOAPAction (可选)").Width(180)
		}

		if proj.ProjectType != "restful" || m.restPayloadType == "json" {
			tokColor := varTokenColor(m.darkTheme)
			for _, tok := range []string{"{{uuid}}", "{{seq}}", "{{timestamp}}"} {
				tokCopy := tok
				ui.Key("var:" + tokCopy)
				if ui.Button(tokCopy).Ghost().XSmall().Color(tokColor).Clicked() {
					m.insertTemplateVar(tokCopy)
				}
			}
			ui.Spacer()
			if lang == "json" && strings.TrimSpace(m.requestBody) != "" {
				if ok, errMsg := validateJSONPayload(m.requestBody); ok {
					badgeChip("JSON", theme.Success.WithAlpha(0.14), theme.Success)
				} else {
					badgeChip("语法错误", theme.Danger.WithAlpha(0.16), theme.Danger).Tooltip(errMsg)
				}
			}
			wrapBtn := ui.Button("换行").XSmall()
			if m.codeWrap {
				wrapBtn = wrapBtn.Secondary()
			} else {
				wrapBtn = wrapBtn.Ghost()
			}
			if wrapBtn.Tooltip("切换代码编辑器自动换行").Clicked() {
				m.codeWrap = !m.codeWrap
				m.savePreferences()
			}
			if ui.Button("重置").Ghost().XSmall().Clicked() {
				if tpl, err := m.app.GenerateRequestTemplate(method.ID); err == nil {
					if proj.ProjectType == "soap" {
						m.requestBody = tpl
					} else if pretty, pErr := formatJSONPretty(tpl); pErr == nil {
						m.requestBody = pretty
					} else {
						m.requestBody = tpl
					}
					m.showToast(ui.ToastInfo, "已重置为默认模板")
				}
			}
			if ui.Button("格式化").Ghost().XSmall().Clicked() {
				m.formatCurrentRequest()
			}
			if ui.Button("复制").Ghost().XSmall().Clicked() {
				m.syncRequestFromEditor()
				m.copyText(m.requestBody, "请求体")
			}
		}
	})
	hairlineH()

	// 编辑区
	if proj.ProjectType == "restful" && m.restPayloadType != "json" {
		ui.Scroll().Grow(1).FillWidth().Pad(12).Gap(8).Scrollbars().Children(func() {
			ui.Text("配置 RESTful 请求参数（支持文本字段或本地文件上传）").FontSize(12).Muted()
			for i := range m.formItems {
				idx := i
				ui.KeyInt(idx)
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.TextField(&m.formItems[idx].Key, "参数名", "Key").Grow(1)
					ph := "Value"
					if m.formItems[idx].Type == "file" {
						ph = "文件路径"
					}
					ui.TextField(&m.formItems[idx].Value, "参数值", ph).Grow(2)
					if m.formItems[idx].Type == "file" {
						if ui.Button("选择文件").Outline().XSmall().Clicked() {
							if p, err := m.app.SelectFile(); err == nil && p != "" {
								m.formItems[idx].Value = p
							}
						}
					}
					itemTypes := []string{"text", "file"}
					ui.Select(&m.formItems[idx].Type, itemTypes, func(t string) string {
						if t == "file" {
							return "文件"
						}
						return "文本"
					}).Width(78).XSmall()
					if quietDeleteButton("删").Clicked() {
						ui.After(func() {
							m.formItems = append(m.formItems[:idx], m.formItems[idx+1:]...)
						})
					}
				})
			}
			if ui.Button("+ 添加 Key-Value").Outline().Small().Clicked() {
				m.formItems = append(m.formItems, RestFormItem{Key: "", Value: "", Type: "text"})
			}
		})
	} else {
		ui.Column().Grow(1).FillWidth().Pad(8).Children(func() {
			if m.reqCodeEditor != nil {
				m.reqCodeEditor.SyncTwoWay(&m.requestBody)
				m.reqCodeEditor.Render("请求体", lang, "在此输入 JSON / XML 请求体...", m.codeWrap, theme.Primary).Grow(1).FillWidth()
			} else {
				ui.TextArea(&m.requestBody, "请求体", "在此输入 JSON / XML 请求体...").Mono().Grow(1).FillWidth()
			}
		})
	}
}

func (m *WorkbenchModel) renderMetadataTab(proj *db.ProtoProject, envPairs []MetadataItem) {
	theme := ui.PageTheme()
	ui.Scroll().Grow(1).FillWidth().Pad(12).Gap(8).Scrollbars().Children(func() {
		hint := "配置单次请求的 gRPC Metadata（可勾选启用或禁用）"
		if proj.ProjectType == "restful" || proj.ProjectType == "soap" {
			hint = "配置单次请求的 HTTP Headers（可勾选启用或禁用）"
		}
		ui.Text(hint).FontSize(12).Muted()

		for i := range m.metadataItems {
			idx := i
			ui.KeyInt(idx)
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Checkbox(&m.metadataItems[idx].Enabled, "启用")
				ui.TextField(&m.metadataItems[idx].Key, "Key", "Key (如 Authorization)").Grow(1)
				ui.TextField(&m.metadataItems[idx].Value, "Value", "Value").Grow(1)
				if quietDeleteButton("删").Clicked() {
					ui.After(func() {
						m.metadataItems = append(m.metadataItems[:idx], m.metadataItems[idx+1:]...)
					})
				}
			})
		}

		if ui.Button("+ 添加 Key-Value").Outline().Small().Clicked() {
			m.metadataItems = append(m.metadataItems, MetadataItem{Key: "", Value: "", Enabled: true})
		}

		if env := m.selectedEnv(); env != nil {
			ui.Column().
				FillWidth().
				Pad(10).
				Gap(6).
				MarginTop(8).
				Radius(6).
				Background(theme.CardElevated).
				Border(1, theme.Border).
				Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Children(func() {
						ui.Text(fmt.Sprintf("来自环境「%s」的继承项 (%d)", env.Name, len(envPairs))).FontSize(12).Bold().Grow(1)
						if ui.Button("编辑环境").Outline().XSmall().Clicked() {
							m.openEnvModal(env)
						}
					})
					if len(envPairs) == 0 {
						ui.Text("当前环境未预设公共 Header / Metadata").FontSize(11).Muted()
					} else {
						for i, pair := range envPairs {
							ui.KeyInt(i)
							ui.Row().FillWidth().Gap(8).Children(func() {
								ui.Text(pair.Key).FontSize(12).Bold().Width(140).Ellipsis()
								ui.Text(pair.Value).FontSize(12).Muted().Grow(1).Ellipsis()
							})
						}
					}
				})
		}
	})
}

func (m *WorkbenchModel) renderMethodExamplesTab() {
	theme := ui.PageTheme()
	ui.Scroll().Grow(1).FillWidth().Pad(12).Gap(8).Scrollbars().Children(func() {
		if len(m.examples) == 0 {
			ui.Text("暂无为该接口保存的预设样例，按 Ctrl+S 可快速保存当前配置。").FontSize(12).Muted()
			return
		}
		for _, ex := range m.examples {
			exCopy := ex
			ui.KeyInt(int(exCopy.ID))
			card := ui.Row().
				FillWidth().
				Pad(10).
				Gap(8).
				Radius(6).
				Items(ui.Center).
				Background(theme.CardElevated).
				Border(1, theme.Border).
				Hover(ui.Look{}.Background(theme.Hover))
			if m.selectedExampleID == exCopy.ID {
				card = card.Border(1, theme.Primary)
			}
			if card.Hit(ui.ID(), "加载样例 "+exCopy.Name).Children(func() {
				ui.Column().Grow(1).Gap(2).Children(func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Text(exCopy.Name).FontSize(13).Bold()
						if exCopy.BatchResultJSON != "" {
							badgeChip("批量", theme.Warning.WithAlpha(0.18), theme.Warning)
						}
					})
					ui.Text(formatDateTime(exCopy.CreatedAt)).FontSize(11).Muted()
				})
				if quietDeleteButton("删除").Clicked() {
					ui.After(func() {
						m.confirmDeleteExample(exCopy)
					})
				}
			}).Clicked() {
				m.loadExample(exCopy)
			}
		}
	})
}

func (m *WorkbenchModel) renderResponsePanel(proj *db.ProtoProject) {
	theme := ui.PageTheme()
	ui.Column().Fill().Background(theme.Background).Children(func() {
		// 顶部标签与单次响应元信息
		ui.Row().FillWidth().PadX(10).PadY(6).Gap(8).Items(ui.Center).Background(theme.Card).Children(func() {
			respTabs := []string{"single", "batch"}
			ui.Tabs(&m.activeRespTab, respTabs, func(t string) string {
				if t == "batch" {
					if m.batchResult != nil {
						return fmt.Sprintf("批量结果 (%d/%d)", m.batchResult.SuccessCount, m.batchResult.CompletedCount)
					}
					return "批量结果"
				}
				return "单次响应"
			}).Line()

			ui.Spacer()

			if m.activeRespTab == "single" && (m.responseStatus != "" || m.responseBody != "" || m.responseError != "") {
				if m.responseElapsed != nil {
					badgeChip(fmt.Sprintf("%d ms", *m.responseElapsed), theme.Muted, theme.MutedForeground)
				}
				if m.responseBody != "" {
					badgeChip(formatByteSize(m.responseBody), theme.Muted, theme.MutedForeground)
				}
				if m.responseStatus != "" {
					statusBadge(m.responseStatus)
				}
				respWrapBtn := ui.Button("换行").XSmall()
				if m.codeWrap {
					respWrapBtn = respWrapBtn.Secondary()
				} else {
					respWrapBtn = respWrapBtn.Ghost()
				}
				if respWrapBtn.Tooltip("切换响应内容自动换行").Clicked() {
					m.codeWrap = !m.codeWrap
					m.savePreferences()
				}
				if ui.Button("复制").Ghost().XSmall().Clicked() {
					txt := m.responseBody
					if txt == "" {
						txt = m.responseError
					}
					m.copyText(txt, "响应内容")
				}
				if ui.Button("清空").Ghost().XSmall().Clicked() {
					m.responseBody = ""
					m.responseStatus = ""
					m.responseError = ""
					m.responseElapsed = nil
				}
			}
		})
		hairlineH()

		if m.activeRespTab == "batch" {
			m.renderBatchResultPanel()
			return
		}

		// 单次响应主体
		if m.reqLoading {
			ui.Column().Fill().Center().Gap(10).Children(func() {
				ui.Spinner()
				ui.Text("正在发送请求，请稍候...").FontSize(13).Muted()
			})
			return
		}

		if m.responseError != "" && m.responseBody == "" {
			ui.Scroll().Grow(1).FillWidth().Pad(12).Scrollbars().Children(func() {
				ui.Column().FillWidth().Pad(12).Gap(6).Radius(6).Background(theme.Danger.WithAlpha(0.12)).Border(1, theme.Danger).Children(func() {
					ui.Text("调用出错").FontSize(13).Bold().Color(theme.Danger)
					ui.Paragraph(m.responseError, 0).FontSize(12).Mono()
				})
			})
			return
		}

		if m.responseBody != "" {
			if fileInfo := parseFileResponseInfo(m.responseBody); fileInfo != nil {
				ui.Column().Fill().Center().Pad(24).Gap(12).Children(func() {
					ui.Text(fileInfo.FileName).FontSize(16).Bold()
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						badgeChip(formatFileBytes(fileInfo.FileSize), theme.Muted, theme.MutedForeground)
						if fileInfo.ContentType != "" {
							badgeChip(fileInfo.ContentType, theme.Info.WithAlpha(0.16), theme.Info)
						}
					})
					if ui.Button("保存下载文件到本地").Primary().Clicked() {
						savedPath, err := m.app.SaveFile(fileInfo.FileName, fileInfo.FileDataB64)
						if err != nil {
							m.showToast(ui.ToastError, "保存文件失败: "+err.Error())
						} else if savedPath != "" {
							m.showToast(ui.ToastSuccess, "文件已保存: "+savedPath)
						}
					}
				})
				return
			}
			ui.Column().Grow(1).FillWidth().Pad(8).Children(func() {
				respLang := detectCodeLanguage(proj.ProjectType, m.responseBody)
				if m.respCodeEditor != nil {
					m.respCodeEditor.SyncReadOnly(m.responseBody)
					m.respCodeEditor.Render("响应结果", respLang, "", m.codeWrap, theme.Primary).Grow(1).FillWidth()
				} else {
					ui.TextArea(&m.responseBody, "响应结果", "").Mono().ReadOnly(true).Grow(1).FillWidth()
				}
			})
			return
		}

		_ = proj
		emptyPanel(
			"等待发送请求",
			"在左侧编辑请求参数后，点击“发送请求” (Ctrl+Enter) 执行单次调用，或点击“批量请求”发起并发压测。",
			"",
			nil,
		)
	})
}
