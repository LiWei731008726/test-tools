package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"grpc-workbench/internal/db"
	"grpc-workbench/internal/soap"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// uiPreferences 持久化用户的面板宽度、显示开关与主题偏好
type uiPreferences struct {
	LeftWidth       float32 `json:"left_width"`
	RightRatio      float32 `json:"right_ratio"`
	CenterRatio     float32 `json:"center_ratio"`
	ShowLeftSidebar bool    `json:"show_left_sidebar"`
	ShowHistory     bool    `json:"show_history"`
	HistoryPageSize int     `json:"history_page_size"`
	DarkTheme       bool    `json:"dark_theme"`
	CodeWrap        *bool   `json:"code_wrap,omitempty"`
}

// WorkbenchModel 持有 Viva 桌面工作台的全部状态与异步调度逻辑
type WorkbenchModel struct {
	app         *App
	delivery    *vivaapp.Delivery
	invalidator *vivaapp.Invalidator

	// 主题与全局提示
	darkTheme bool
	theme     gfx.Theme
	toaster   ui.Toaster

	// 面板尺寸与显隐控制
	leftSplit       ui.SplitterState
	centerSplit     ui.SplitterState
	rightSplit      ui.SplitterState
	batchListSplit  ui.SplitterState
	showLeftSidebar bool
	showHistory     bool
	prefsPath       string

	// 项目与接口树状态
	projects          []db.ProtoProject
	selectedProjectID int64
	projectVersions   []db.ProjectVersion
	selectedVersionID int64
	versionsLoading   bool
	methods           []db.RPCMethod
	selectedMethodID  int64
	sidebarTab        string // "api" | "examples"
	searchQuery       string
	searchFocusTarget string
	collapsedPkgs     map[string]bool
	collapsedSvcs     map[string]bool

	// 环境与项目覆盖配置
	envs             []db.Environment
	selectedEnvID    int64
	projectOverrides map[int64]db.ProjectEnvConfig

	// 请求与响应工作区状态
	activeReqTab      string // "request" | "metadata" | "examples"
	activeRespTab     string // "single" | "batch"
	requestBody       string
	restPayloadType   string // "json" | "form-data" | "file"
	formItems         []RestFormItem
	soapVersion       string // "soap11" | "soap12"
	soapAction        string
	metadataItems     []MetadataItem
	codeWrap          bool
	reqCodeEditor     *SyntaxCodeEditor
	respCodeEditor    *SyntaxCodeEditor
	batchDetailEditor *SyntaxCodeEditor

	// 单次调用结果
	reqLoading      bool
	responseBody    string
	responseStatus  string
	responseError   string
	responseElapsed *int64

	// 预设样例状态
	examples          []db.RequestExample
	projectExamples   []db.RequestExample
	selectedExampleID int64

	// 批量并发调用状态
	batchRunning       bool
	batchProgress      *BatchProgressEvent
	batchResult        *BatchCallResult
	batchError         string
	batchFilter        string // "all" | "success" | "failure"
	batchSelectedIndex int
	batchTotalInput    string
	batchConcInput     string
	batchDelayInput    string
	batchSaveHistory   bool

	// 历史记录与分页
	history         []db.CallHistory
	historySearch   string
	historyFilter   string // "all" | "ok" | "err" | "project"
	historyPageSize int
	historyPage     int
	activeHistoryID int64

	// 弹窗开关与表单状态
	showImportModal   bool
	importProjName    string
	importVersion     string
	importProjectType string // "grpc" | "restful" | "soap"
	importSourceType  string // "file" | "url"
	importFilePath    string
	importFolderPath  string
	importURL         string
	importLoading     bool
	importError       string
	importDrop        ui.FileDropState

	showUpdateModal  bool
	updateVersion    string
	updateSourceType string // "file" | "url"
	updateFilePath   string
	updateFolderPath string
	updateURL        string
	updateLoading    bool
	updateError      string
	updateDrop       ui.FileDropState

	showEnvModal     bool
	editingEnvID     int64
	envFormName      string
	envFormHost      string
	envFormPort      string
	envFormTimeout   string
	envFormTLS       bool
	envFormMetadata  []MetadataItem
	envFormOverrides map[int64]*envOverrideDraft
	envFormError     string

	showSaveExampleModal bool
	saveExampleMode      string // "new" | "overwrite"
	saveExampleName      string
	overwriteExampleID   int64

	showVersionsModal bool
	editingVersionID  int64
	editingVersionTxt string
	versionModalError string

	showBatchModal  bool
	batchModalError string

	// 统一确认弹窗
	confirmOpen    bool
	confirmTitle   string
	confirmMessage string
	confirmAction  func()

	// 后台投递回调（无 Delivery 时的测试兜底）
	fallbackMu sync.Mutex
}

type envOverrideDraft struct {
	Port     string
	BasePath string
}

// NewWorkbenchModel 创建并初始化工作台模型
func NewWorkbenchModel(backend *App, delivery *vivaapp.Delivery, invalidator *vivaapp.Invalidator) *WorkbenchModel {
	prefs := loadUIPreferences(backend)
	m := &WorkbenchModel{
		app:               backend,
		delivery:          delivery,
		invalidator:       invalidator,
		darkTheme:         prefs.DarkTheme,
		theme:             newWorkbenchTheme(prefs.DarkTheme),
		leftSplit:         ui.SplitterState{Pos: prefs.LeftWidth},
		centerSplit:       ui.SplitterState{Ratio: prefs.CenterRatio},
		rightSplit:        ui.SplitterState{Ratio: prefs.RightRatio},
		batchListSplit:    ui.SplitterState{Ratio: 0.45},
		showLeftSidebar:   prefs.ShowLeftSidebar,
		showHistory:       prefs.ShowHistory,
		prefsPath:         getUIPreferencesPath(),
		collapsedPkgs:     make(map[string]bool),
		collapsedSvcs:     make(map[string]bool),
		projectOverrides:  make(map[int64]db.ProjectEnvConfig),
		envFormOverrides:  make(map[int64]*envOverrideDraft),
		sidebarTab:        "api",
		activeReqTab:      "request",
		activeRespTab:     "single",
		requestBody:       "{\n  \n}",
		restPayloadType:   "json",
		soapVersion:       "soap11",
		metadataItems:     []MetadataItem{{Key: "", Value: "", Enabled: true}},
		batchFilter:       "all",
		batchTotalInput:   "20",
		batchConcInput:    "5",
		batchDelayInput:   "0",
		batchSaveHistory:  true,
		historyFilter:     "all",
		historyPageSize:   prefs.HistoryPageSize,
		historyPage:       1,
		importProjectType: "grpc",
		importSourceType:  "file",
		updateSourceType:  "file",
		saveExampleMode:   "new",
		codeWrap:          prefs.CodeWrap == nil || *prefs.CodeWrap,
	}
	isDarkFn := func() bool { return m.darkTheme }
	m.reqCodeEditor = newSyntaxCodeEditor(m.requestBody, false, isDarkFn)
	m.respCodeEditor = newSyntaxCodeEditor("", true, isDarkFn)
	m.batchDetailEditor = newSyntaxCodeEditor("", true, isDarkFn)
	if m.app != nil {
		m.app.onBatchProgress = func(ev BatchProgressEvent) {
			m.post(func() {
				copied := ev
				m.batchProgress = &copied
			})
		}
	}
	return m
}

func getUIPreferencesPath() string {
	dbPath, err := db.GetDBPath()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(dbPath), "ui_state.json")
}

func loadUIPreferences(backend *App) uiPreferences {
	prefs := uiPreferences{
		LeftWidth:       300,
		RightRatio:      0.72,
		CenterRatio:     0.50,
		ShowLeftSidebar: true,
		ShowHistory:     true,
		HistoryPageSize: 20,
		DarkTheme:       true,
	}
	path := getUIPreferencesPath()
	if path == "" || backend == nil {
		return prefs
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return prefs
	}
	_ = json.Unmarshal(data, &prefs)
	if prefs.LeftWidth < 220 {
		prefs.LeftWidth = 300
	}
	if prefs.RightRatio <= 0.35 || prefs.RightRatio >= 0.88 {
		prefs.RightRatio = 0.72
	}
	if prefs.CenterRatio <= 0.15 || prefs.CenterRatio >= 0.85 {
		prefs.CenterRatio = 0.50
	}
	if prefs.HistoryPageSize <= 0 {
		prefs.HistoryPageSize = 20
	}
	return prefs
}

func (m *WorkbenchModel) savePreferences() {
	if m.prefsPath == "" {
		return
	}
	wrap := m.codeWrap
	prefs := uiPreferences{
		LeftWidth:       m.leftSplit.Pos,
		RightRatio:      m.rightSplit.Ratio,
		CenterRatio:     m.centerSplit.Ratio,
		ShowLeftSidebar: m.showLeftSidebar,
		ShowHistory:     m.showHistory,
		HistoryPageSize: m.historyPageSize,
		DarkTheme:       m.darkTheme,
		CodeWrap:        &wrap,
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err == nil {
		_ = os.WriteFile(m.prefsPath, data, 0644)
	}
}

// post 将状态更新安全投递到窗口主线程并触发重绘
func (m *WorkbenchModel) post(fn func()) {
	if m.delivery != nil {
		m.delivery.Post(func() {
			fn()
			if m.invalidator != nil {
				m.invalidator.Invalidate()
			}
		})
		return
	}
	m.fallbackMu.Lock()
	defer m.fallbackMu.Unlock()
	fn()
	if m.invalidator != nil {
		m.invalidator.Invalidate()
	}
}

// showToast 弹出统一提示消息
func (m *WorkbenchModel) showToast(kind ui.ToastKind, title string) {
	m.toaster.Show(title, "", kind)
}

// toggleTheme 切换亮色/暗色主题
func (m *WorkbenchModel) toggleTheme() {
	m.darkTheme = !m.darkTheme
	m.theme = newWorkbenchTheme(m.darkTheme)
	m.savePreferences()
}

// selectedProject 返回当前选中的项目指针
func (m *WorkbenchModel) selectedProject() *db.ProtoProject {
	for i := range m.projects {
		if m.projects[i].ID == m.selectedProjectID {
			return &m.projects[i]
		}
	}
	return nil
}

// selectedMethod 返回当前选中的方法指针
func (m *WorkbenchModel) selectedMethod() *db.RPCMethod {
	for i := range m.methods {
		if m.methods[i].ID == m.selectedMethodID {
			return &m.methods[i]
		}
	}
	return nil
}

// selectedEnv 返回当前选中的环境指针
func (m *WorkbenchModel) selectedEnv() *db.Environment {
	for i := range m.envs {
		if m.envs[i].ID == m.selectedEnvID {
			return &m.envs[i]
		}
	}
	return nil
}

// selectedExample 返回当前加载的预设样例指针
func (m *WorkbenchModel) selectedExample() *db.RequestExample {
	for i := range m.examples {
		if m.examples[i].ID == m.selectedExampleID {
			return &m.examples[i]
		}
	}
	return nil
}

// loadInitialData 同步或异步加载项目、环境与历史记录
func (m *WorkbenchModel) loadInitialData() {
	if m.app == nil || m.app.sqlDB == nil {
		return
	}
	projects, err := m.app.GetProtoProjects()
	if err != nil {
		fmt.Printf("[ERROR] Failed to load projects: %v\n", err)
	}
	envs, err := m.app.GetEnvironments()
	if err != nil {
		fmt.Printf("[ERROR] Failed to load environments: %v\n", err)
	}
	history, err := m.app.GetCallHistory(0, 0, "", 200)
	if err != nil {
		fmt.Printf("[ERROR] Failed to load call history: %v\n", err)
	}

	m.projects = projects
	m.envs = envs
	m.history = history

	if m.selectedProjectID == 0 && len(projects) > 0 {
		m.selectProject(projects[0].ID)
	}
	if m.selectedEnvID == 0 && len(envs) > 0 {
		m.selectEnv(envs[0].ID)
	}
}

// refreshHistory 刷新调用历史列表
func (m *WorkbenchModel) refreshHistory() {
	if m.app == nil || m.app.sqlDB == nil {
		return
	}
	history, err := m.app.GetCallHistory(0, 0, "", 200)
	if err != nil {
		fmt.Printf("[ERROR] Failed to refresh history: %v\n", err)
		return
	}
	m.history = history
}

// selectProject 切换当前项目并加载方法列表、项目样例与历史版本
func (m *WorkbenchModel) selectProject(projectID int64) {
	m.selectedProjectID = projectID
	m.selectedMethodID = 0
	m.selectedExampleID = 0
	m.responseBody = ""
	m.responseStatus = ""
	m.responseError = ""
	m.responseElapsed = nil
	m.batchResult = nil
	m.batchError = ""

	if projectID == 0 || m.app == nil || m.app.sqlDB == nil {
		m.methods = nil
		m.projectExamples = nil
		m.projectVersions = nil
		return
	}

	if proj := m.selectedProject(); proj != nil {
		m.selectedVersionID = proj.CurrentVersionID
	}

	methods, err := m.app.GetRPCMethods(projectID)
	if err != nil {
		fmt.Printf("[ERROR] Failed to load methods for project %d: %v\n", projectID, err)
	}
	m.methods = methods

	examples, err := m.app.GetProjectExamples(projectID)
	if err != nil {
		fmt.Printf("[ERROR] Failed to load project examples for project %d: %v\n", projectID, err)
	}
	m.projectExamples = examples

	versions, err := m.app.GetProjectVersions(projectID)
	if err != nil {
		fmt.Printf("[ERROR] Failed to load versions for project %d: %v\n", projectID, err)
	}
	m.projectVersions = versions
}

// selectEnv 切换当前环境并加载项目级覆盖配置
func (m *WorkbenchModel) selectEnv(envID int64) {
	m.selectedEnvID = envID
	m.projectOverrides = make(map[int64]db.ProjectEnvConfig)
	if envID == 0 || m.app == nil || m.app.sqlDB == nil {
		return
	}
	cfgs, err := m.app.GetProjectEnvConfigs(envID)
	if err != nil {
		fmt.Printf("[ERROR] Failed to load project env configs for env %d: %v\n", envID, err)
		return
	}
	for _, cfg := range cfgs {
		m.projectOverrides[cfg.ProjectID] = cfg
	}
}

// selectMethod 选中接口并加载默认请求模板与关联样例
func (m *WorkbenchModel) selectMethod(methodID int64) {
	m.selectedMethodID = methodID
	m.selectedExampleID = 0
	m.responseBody = ""
	m.responseStatus = ""
	m.responseError = ""
	m.responseElapsed = nil
	m.batchResult = nil
	m.batchError = ""
	m.activeRespTab = "single"
	m.metadataItems = []MetadataItem{{Key: "", Value: "", Enabled: true}}

	method := m.selectedMethod()
	if method == nil || m.app == nil {
		return
	}

	// 按协议初始化默认配置
	proj := m.selectedProject()
	if proj != nil && proj.ProjectType == "soap" {
		meta := soap.UnmarshalMethodMeta(method.ResponseType)
		m.soapVersion = soap.NormalizeSOAPVersion(method.RequestType)
		m.soapAction = meta.SOAPAction
	} else {
		m.restPayloadType = "json"
		m.formItems = nil
	}

	tpl, err := m.app.GenerateRequestTemplate(methodID)
	if err != nil {
		fmt.Printf("[WARN] Failed to generate template for method %d: %v\n", methodID, err)
		m.requestBody = "{}"
	} else {
		if proj != nil && proj.ProjectType == "soap" {
			m.requestBody = tpl
		} else if pretty, pErr := formatJSONPretty(tpl); pErr == nil {
			m.requestBody = pretty
		} else {
			m.requestBody = tpl
		}
	}

	exs, err := m.app.GetExamples(methodID)
	if err != nil {
		fmt.Printf("[ERROR] Failed to get examples for method %d: %v\n", methodID, err)
	}
	m.examples = exs
}

// loadExample 加载预设样例到工作区
func (m *WorkbenchModel) loadExample(ex db.RequestExample) {
	if m.selectedMethodID != ex.MethodID {
		m.selectMethod(ex.MethodID)
	}
	m.selectedExampleID = ex.ID
	m.requestBody = ex.RequestJSON
	m.metadataItems = parseMetadataItems(ex.MetadataJSON)

	proj := m.selectedProject()
	if proj != nil && proj.ProjectType == "restful" {
		var arr []RestFormItem
		if err := json.Unmarshal([]byte(strings.TrimSpace(ex.RequestJSON)), &arr); err == nil && len(arr) > 0 && arr[0].Key != "" {
			hasFile := false
			for _, it := range arr {
				if it.Type == "file" {
					hasFile = true
					break
				}
			}
			if hasFile {
				m.restPayloadType = "file"
			} else {
				m.restPayloadType = "form-data"
			}
			m.formItems = arr
		} else {
			m.restPayloadType = "json"
			m.formItems = nil
		}
	}

	if ex.BatchResultJSON != "" {
		var br BatchCallResult
		if err := json.Unmarshal([]byte(ex.BatchResultJSON), &br); err == nil {
			m.batchResult = &br
			m.activeRespTab = "batch"
			if len(br.Items) > 0 {
				m.batchSelectedIndex = br.Items[0].Index
			}
		}
	} else {
		m.batchResult = nil
		m.activeRespTab = "single"
	}

	if ex.ResponseExampleJSON != "" {
		m.responseBody = ex.ResponseExampleJSON
		m.responseStatus = "LOADED_EXAMPLE"
		m.responseError = ""
		m.responseElapsed = nil
	}
}

// syncRequestFromEditor 确保将代码编辑器里的最新编辑同步回 requestBody
func (m *WorkbenchModel) syncRequestFromEditor() {
	if m.reqCodeEditor != nil {
		m.reqCodeEditor.PullInto(&m.requestBody)
	}
}

// isExampleDirty 检查当前请求是否相对已加载样例存在未保存修改
func (m *WorkbenchModel) isExampleDirty() bool {
	m.syncRequestFromEditor()
	ex := m.selectedExample()
	if ex == nil {
		return false
	}
	if m.requestBody != ex.RequestJSON {
		return true
	}
	if !isMetadataEqual(m.metadataItems, parseMetadataItems(ex.MetadataJSON)) {
		return true
	}
	return false
}

// invokeCurrent 执行单次接口调用（异步后台运行，通过 post 回到 UI 线程）
func (m *WorkbenchModel) invokeCurrent() {
	if m.reqLoading || m.batchRunning {
		return
	}
	m.syncRequestFromEditor()
	method := m.selectedMethod()
	env := m.selectedEnv()
	proj := m.selectedProject()
	if method == nil || env == nil || proj == nil {
		m.showToast(ui.ToastWarning, "请先选择接口与目标环境")
		return
	}

	reqBody := m.requestBody
	if proj.ProjectType == "restful" && m.restPayloadType != "json" {
		reqBody = serializeRestFormItems(m.formItems)
	}
	metaJSON := serializeMetadataItems(m.metadataItems)
	methodID := method.ID
	envID := env.ID
	projType := proj.ProjectType
	soapVer := m.soapVersion
	soapAct := m.soapAction

	m.reqLoading = true
	m.activeRespTab = "single"
	m.responseError = ""
	m.responseStatus = ""

	go func() {
		var hist *db.CallHistory
		var err error
		switch projType {
		case "restful":
			hist, err = m.app.InvokeRESTful(methodID, envID, reqBody, metaJSON)
		case "soap":
			hist, err = m.app.InvokeSOAP(methodID, envID, reqBody, metaJSON, soapVer, soapAct)
		default:
			hist, err = m.app.InvokeGRPC(methodID, envID, reqBody, metaJSON)
		}

		m.post(func() {
			m.reqLoading = false
			if err != nil {
				m.responseError = err.Error()
				m.responseStatus = "ERROR"
				m.showToast(ui.ToastError, "请求执行失败")
				return
			}
			if hist != nil {
				m.responseStatus = hist.GRPCStatus
				elapsed := hist.ElapsedMS
				m.responseElapsed = &elapsed
				if hist.ErrorMessage != "" && hist.ResponseJSON == "" {
					m.responseError = hist.ErrorMessage
					m.responseBody = ""
				} else {
					m.responseError = hist.ErrorMessage
					if pretty, pErr := formatJSONPretty(hist.ResponseJSON); pErr == nil {
						m.responseBody = pretty
					} else if prettyXML, xErr := formatXMLPretty(hist.ResponseJSON); xErr == nil && strings.HasPrefix(strings.TrimSpace(hist.ResponseJSON), "<") {
						m.responseBody = prettyXML
					} else {
						m.responseBody = hist.ResponseJSON
					}
				}
			}
			m.refreshHistory()
		})
	}()
}

// startBatchInvoke 校验并启动批量并发请求
func (m *WorkbenchModel) startBatchInvoke() {
	m.syncRequestFromEditor()
	total, err := strconv.Atoi(strings.TrimSpace(m.batchTotalInput))
	if err != nil || total < 1 || total > 1000 {
		m.batchModalError = "总请求数必须在 1 到 1000 之间"
		return
	}
	conc, err := strconv.Atoi(strings.TrimSpace(m.batchConcInput))
	if err != nil || conc < 1 || conc > 200 {
		m.batchModalError = "并发协程数必须在 1 到 200 之间"
		return
	}
	delay, err := strconv.Atoi(strings.TrimSpace(m.batchDelayInput))
	if err != nil || delay < 0 || delay > 60000 {
		m.batchModalError = "Worker 间隔必须在 0 到 60000 ms 之间"
		return
	}

	method := m.selectedMethod()
	env := m.selectedEnv()
	proj := m.selectedProject()
	if method == nil || env == nil || proj == nil {
		m.batchModalError = "请先选择有效的接口和目标环境"
		return
	}

	reqBody := m.requestBody
	if proj.ProjectType == "restful" && m.restPayloadType != "json" {
		reqBody = serializeRestFormItems(m.formItems)
	}
	reqType := ""
	if proj.ProjectType == "restful" {
		reqType = m.restPayloadType
	}
	req := BatchInvokeRequest{
		MethodID:      method.ID,
		EnvironmentID: env.ID,
		RequestJSON:   reqBody,
		MetadataJSON:  serializeMetadataItems(m.metadataItems),
		RequestType:   reqType,
		SOAPVersion:   m.soapVersion,
		SOAPAction:    m.soapAction,
		TotalRequests: total,
		Concurrency:   conc,
		DelayMS:       delay,
		SaveHistory:   m.batchSaveHistory,
	}

	m.batchModalError = ""
	m.showBatchModal = false
	m.batchRunning = true
	m.batchError = ""
	m.batchResult = nil
	m.batchProgress = &BatchProgressEvent{
		TotalRequests: total,
	}
	m.activeRespTab = "batch"

	go func() {
		res, err := m.app.BatchInvoke(req)
		m.post(func() {
			m.batchRunning = false
			if err != nil {
				m.batchError = err.Error()
				m.showToast(ui.ToastError, "批量调用执行失败")
				return
			}
			m.batchResult = res
			m.batchFilter = "all"
			if res != nil && len(res.Items) > 0 {
				// 优先选中第一条失败项
				selected := res.Items[0].Index
				for _, it := range res.Items {
					if !it.Success {
						selected = it.Index
						break
					}
				}
				m.batchSelectedIndex = selected
			}
			m.refreshHistory()
			m.showToast(ui.ToastSuccess, "批量并发请求完成")
		})
	}()
}

// cancelBatchInvoke 中断正在进行的批量请求
func (m *WorkbenchModel) cancelBatchInvoke() {
	if m.app != nil {
		m.app.CancelBatchInvoke()
	}
}

// restoreHistory 点击历史卡片还原请求与响应快照到工作区
func (m *WorkbenchModel) restoreHistory(h db.CallHistory) {
	m.activeHistoryID = h.ID
	if h.ProjectName != "" {
		for _, p := range m.projects {
			if p.Name == h.ProjectName && p.ID != m.selectedProjectID {
				m.selectProject(p.ID)
				break
			}
		}
	}
	if h.EnvironmentID > 0 && h.EnvironmentID != m.selectedEnvID {
		m.selectEnv(h.EnvironmentID)
	}
	// 优先按 MethodID 匹配，其次按服务与方法名匹配
	matched := false
	for _, method := range m.methods {
		if h.MethodID > 0 && method.ID == h.MethodID {
			m.selectedMethodID = method.ID
			matched = true
			break
		}
	}
	if !matched {
		for _, method := range m.methods {
			if method.ServiceName == h.ServiceName && method.MethodName == h.MethodName {
				m.selectedMethodID = method.ID
				break
			}
		}
	}
	m.selectedExampleID = 0
	m.requestBody = h.RequestJSON
	m.metadataItems = parseMetadataItems(h.MetadataJSON)

	if h.IsBatch && h.ResponseJSON != "" {
		var br BatchCallResult
		if err := json.Unmarshal([]byte(h.ResponseJSON), &br); err == nil && len(br.Items) > 0 {
			m.batchResult = &br
			m.activeRespTab = "batch"
			m.batchSelectedIndex = br.Items[0].Index
			m.showToast(ui.ToastInfo, "已还原批量历史记录到工作台")
			return
		}
	}
	m.batchResult = nil
	m.activeRespTab = "single"
	m.responseStatus = h.GRPCStatus
	elapsed := h.ElapsedMS
	m.responseElapsed = &elapsed
	m.responseError = h.ErrorMessage
	if pretty, err := formatJSONPretty(h.ResponseJSON); err == nil {
		m.responseBody = pretty
	} else {
		m.responseBody = h.ResponseJSON
	}
	m.showToast(ui.ToastInfo, "已还原历史记录到工作台")
}

// formatCurrentRequest 格式化当前请求体（JSON 或 XML）
func (m *WorkbenchModel) formatCurrentRequest() {
	m.syncRequestFromEditor()
	proj := m.selectedProject()
	if proj != nil && proj.ProjectType == "soap" {
		out, err := formatXMLPretty(m.requestBody)
		if err != nil {
			m.showToast(ui.ToastError, "XML 格式化失败: "+err.Error())
			return
		}
		m.requestBody = out
		m.showToast(ui.ToastSuccess, "XML 已格式化")
		return
	}
	out, err := formatJSONPretty(m.requestBody)
	if err != nil {
		m.showToast(ui.ToastError, "JSON 格式化失败: "+err.Error())
		return
	}
	m.requestBody = out
	m.showToast(ui.ToastSuccess, "JSON 已格式化")
}

// copyText 复制文本到系统剪贴板并弹出提示
func (m *WorkbenchModel) copyText(text, label string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := vivaapp.SetClipboardText(text); err != nil {
		m.showToast(ui.ToastError, "复制失败")
		return
	}
	m.showToast(ui.ToastSuccess, "已复制"+label)
}

// insertTemplateVar 将动态模板变量插入到当前请求体光标处（或末尾）
func (m *WorkbenchModel) insertTemplateVar(token string) {
	if m.reqCodeEditor != nil {
		m.syncRequestFromEditor()
		m.requestBody = m.reqCodeEditor.InsertAtCaret(token)
		return
	}
	if strings.TrimSpace(m.requestBody) == "" {
		m.requestBody = token
		return
	}
	m.requestBody += token
}

// openImportModal 打开新建项目弹窗并重置表单
func (m *WorkbenchModel) openImportModal() {
	m.showImportModal = true
	m.importProjName = ""
	m.importVersion = ""
	m.importFilePath = ""
	m.importFolderPath = ""
	m.importURL = ""
	m.importError = ""
	m.importLoading = false
}

// submitImportProject 提交导入新项目
func (m *WorkbenchModel) submitImportProject() {
	name := strings.TrimSpace(m.importProjName)
	if name == "" {
		m.importError = "请输入项目名称"
		return
	}
	if m.importSourceType == "url" {
		if strings.TrimSpace(m.importURL) == "" {
			m.importError = "请输入配置 URL 地址"
			return
		}
	} else if m.importFilePath == "" && m.importFolderPath == "" {
		m.importError = "请选择本地文件、文件夹或拖拽文件到此处"
		return
	}

	m.importLoading = true
	m.importError = ""
	projType := m.importProjectType
	srcType := m.importSourceType
	filePath := m.importFilePath
	folderPath := m.importFolderPath
	urlStr := strings.TrimSpace(m.importURL)
	ver := strings.TrimSpace(m.importVersion)

	go func() {
		var proj *db.ProtoProject
		var err error
		if srcType == "url" {
			proj, err = m.app.ImportProjectFromURL(name, urlStr, projType, ver)
		} else if folderPath != "" {
			proj, err = m.app.ImportProtoProjectFromDirectory(name, folderPath, ver)
		} else {
			switch projType {
			case "restful":
				proj, err = m.app.ImportRestfulProjectFromFilePath(name, filePath, ver)
			case "soap":
				proj, err = m.app.ImportSOAPProjectFromFilePath(name, filePath, ver)
			default:
				proj, err = m.app.ImportProtoProjectFromFilePath(name, filePath, ver)
			}
		}

		m.post(func() {
			m.importLoading = false
			if err != nil {
				m.importError = err.Error()
				return
			}
			m.showImportModal = false
			projects, _ := m.app.GetProtoProjects()
			m.projects = projects
			if proj != nil {
				m.selectProject(proj.ID)
			}
			m.showToast(ui.ToastSuccess, "项目导入成功")
		})
	}()
}

// openUpdateModal 打开更新项目弹窗
func (m *WorkbenchModel) openUpdateModal() {
	if m.selectedProject() == nil {
		return
	}
	m.showUpdateModal = true
	m.updateVersion = ""
	m.updateFilePath = ""
	m.updateFolderPath = ""
	m.updateURL = ""
	m.updateError = ""
	m.updateLoading = false
}

// submitUpdateProject 提交更新当前项目定义
func (m *WorkbenchModel) submitUpdateProject() {
	proj := m.selectedProject()
	if proj == nil {
		return
	}
	if m.updateSourceType == "url" {
		if strings.TrimSpace(m.updateURL) == "" {
			m.updateError = "请输入配置 URL 地址"
			return
		}
	} else if m.updateFilePath == "" && m.updateFolderPath == "" {
		m.updateError = "请选择本地文件或文件夹"
		return
	}

	m.updateLoading = true
	m.updateError = ""
	projID := proj.ID
	projType := proj.ProjectType
	srcType := m.updateSourceType
	filePath := m.updateFilePath
	folderPath := m.updateFolderPath
	urlStr := strings.TrimSpace(m.updateURL)
	ver := strings.TrimSpace(m.updateVersion)

	go func() {
		var updated *db.ProtoProject
		var err error
		if srcType == "url" {
			updated, err = m.app.UpdateProjectFromURL(projID, urlStr, projType, ver)
		} else if folderPath != "" {
			updated, err = m.app.UpdateProtoProjectFromDirectory(projID, folderPath, ver)
		} else {
			switch projType {
			case "restful":
				updated, err = m.app.UpdateRestfulProjectFromFilePath(projID, filePath, ver)
			case "soap":
				updated, err = m.app.UpdateSOAPProjectFromFilePath(projID, filePath, ver)
			default:
				updated, err = m.app.UpdateProtoProjectFromFilePath(projID, filePath, ver)
			}
		}

		m.post(func() {
			m.updateLoading = false
			if err != nil {
				m.updateError = err.Error()
				return
			}
			m.showUpdateModal = false
			projects, _ := m.app.GetProtoProjects()
			m.projects = projects
			if updated != nil {
				m.selectProject(updated.ID)
			}
			m.showToast(ui.ToastSuccess, "项目更新成功并生成新版本")
		})
	}()
}

// openEnvModal 打开环境管理弹窗
func (m *WorkbenchModel) openEnvModal(target *db.Environment) {
	m.showEnvModal = true
	m.envFormError = ""
	if target == nil && len(m.envs) > 0 {
		target = m.selectedEnv()
	}
	m.loadEnvDraft(target)
}

func (m *WorkbenchModel) loadEnvDraft(target *db.Environment) {
	m.envFormOverrides = make(map[int64]*envOverrideDraft)
	if target == nil {
		m.editingEnvID = 0
		m.envFormName = ""
		m.envFormHost = ""
		m.envFormPort = "50051"
		m.envFormTimeout = "30"
		m.envFormTLS = false
		m.envFormMetadata = []MetadataItem{{Key: "", Value: "", Enabled: true}}
		return
	}
	m.editingEnvID = target.ID
	m.envFormName = target.Name
	m.envFormHost = target.Host
	m.envFormPort = strconv.Itoa(target.Port)
	m.envFormTimeout = strconv.Itoa(target.TimeoutSec)
	m.envFormTLS = target.TLSEnabled
	m.envFormMetadata = parseMetadataItems(target.MetadataJSON)
	if m.app != nil && m.app.sqlDB != nil {
		cfgs, _ := m.app.GetProjectEnvConfigs(target.ID)
		for _, cfg := range cfgs {
			portStr := ""
			if cfg.Port > 0 {
				portStr = strconv.Itoa(cfg.Port)
			}
			m.envFormOverrides[cfg.ProjectID] = &envOverrideDraft{
				Port:     portStr,
				BasePath: cfg.BasePath,
			}
		}
	}
}

// saveEnvForm 保存环境配置及项目级覆盖
func (m *WorkbenchModel) saveEnvForm() {
	name := strings.TrimSpace(m.envFormName)
	host := strings.TrimSpace(m.envFormHost)
	port, err := strconv.Atoi(strings.TrimSpace(m.envFormPort))
	if name == "" || host == "" || err != nil || port <= 0 {
		m.envFormError = "请填写有效的环境名称、Host 和端口"
		return
	}
	timeout, err := strconv.Atoi(strings.TrimSpace(m.envFormTimeout))
	if err != nil || timeout < 0 {
		timeout = 30
	}
	metaJSON := serializeMetadataItems(m.envFormMetadata)
	saved, err := m.app.SaveEnvironment(m.editingEnvID, name, host, port, m.envFormTLS, metaJSON, timeout)
	if err != nil {
		m.envFormError = err.Error()
		return
	}
	if saved != nil {
		for projID, draft := range m.envFormOverrides {
			overridePort := 0
			if p, pErr := strconv.Atoi(strings.TrimSpace(draft.Port)); pErr == nil && p > 0 {
				overridePort = p
			}
			_ = m.app.SaveProjectEnvConfig(projID, saved.ID, overridePort, strings.TrimSpace(draft.BasePath))
		}
	}
	m.envs, _ = m.app.GetEnvironments()
	if saved != nil {
		m.selectEnv(saved.ID)
		m.loadEnvDraft(saved)
	}
	m.envFormError = ""
	m.showToast(ui.ToastSuccess, "环境配置已保存")
}

// openSaveExampleModal 打开保存样例弹窗
func (m *WorkbenchModel) openSaveExampleModal() {
	if m.selectedMethod() == nil {
		return
	}
	m.showSaveExampleModal = true
	if ex := m.selectedExample(); ex != nil {
		m.saveExampleMode = "overwrite"
		m.overwriteExampleID = ex.ID
		m.saveExampleName = ex.Name
	} else {
		m.saveExampleMode = "new"
		m.overwriteExampleID = 0
		m.saveExampleName = ""
	}
}

// submitSaveExample 保存或覆盖预设样例
func (m *WorkbenchModel) submitSaveExample() {
	m.syncRequestFromEditor()
	method := m.selectedMethod()
	if method == nil {
		return
	}
	name := strings.TrimSpace(m.saveExampleName)
	if name == "" {
		m.showToast(ui.ToastWarning, "请输入样例名称")
		return
	}
	var targetID int64
	if m.saveExampleMode == "overwrite" && m.overwriteExampleID > 0 {
		targetID = m.overwriteExampleID
	}
	reqBody := m.requestBody
	proj := m.selectedProject()
	if proj != nil && proj.ProjectType == "restful" && m.restPayloadType != "json" {
		reqBody = serializeRestFormItems(m.formItems)
	}
	batchJSON := ""
	if m.batchResult != nil {
		if data, err := json.Marshal(m.batchResult); err == nil {
			batchJSON = string(data)
		}
	}
	saved, err := m.app.SaveExample(targetID, method.ID, name, reqBody, serializeMetadataItems(m.metadataItems), m.responseBody, batchJSON)
	if err != nil {
		m.showToast(ui.ToastError, "保存样例失败: "+err.Error())
		return
	}
	m.showSaveExampleModal = false
	m.examples, _ = m.app.GetExamples(method.ID)
	if proj != nil {
		m.projectExamples, _ = m.app.GetProjectExamples(proj.ID)
	}
	if saved != nil {
		m.selectedExampleID = saved.ID
	}
	m.showToast(ui.ToastSuccess, "预设样例已保存")
}

// switchVersion 切换项目版本
func (m *WorkbenchModel) switchVersion(versionID int64) {
	proj := m.selectedProject()
	if proj == nil || versionID == 0 || versionID == proj.CurrentVersionID {
		return
	}
	updated, err := m.app.SwitchProjectVersion(proj.ID, versionID)
	if err != nil {
		m.versionModalError = err.Error()
		m.showToast(ui.ToastError, "切换版本失败")
		return
	}
	m.projects, _ = m.app.GetProtoProjects()
	if updated != nil {
		m.selectProject(updated.ID)
	}
	m.showToast(ui.ToastSuccess, "已切换项目版本")
}

// exportProjectZip 导出当前项目 ZIP
func (m *WorkbenchModel) exportProjectZip() {
	proj := m.selectedProject()
	if proj == nil {
		return
	}
	b64, err := m.app.ExportProtoProjectZip(proj.ID)
	if err != nil {
		m.showToast(ui.ToastError, "导出失败: "+err.Error())
		return
	}
	savedPath, err := m.app.SaveFile(proj.Name+".zip", b64)
	if err != nil {
		m.showToast(ui.ToastError, "保存文件失败: "+err.Error())
		return
	}
	if savedPath != "" {
		m.showToast(ui.ToastSuccess, "项目已导出")
	}
}

// exportVersionZip 导出指定版本 ZIP
func (m *WorkbenchModel) exportVersionZip(v db.ProjectVersion) {
	proj := m.selectedProject()
	if proj == nil {
		return
	}
	b64, err := m.app.ExportProjectVersionZip(proj.ID, v.ID)
	if err != nil {
		m.versionModalError = err.Error()
		return
	}
	savedPath, err := m.app.SaveFile(fmt.Sprintf("%s-%s.zip", proj.Name, v.Version), b64)
	if err == nil && savedPath != "" {
		m.showToast(ui.ToastSuccess, "版本 ZIP 已导出")
	}
}

// groupedMethodsResult 返回过滤并按 Package -> Service 排序后的接口树
type serviceGroup struct {
	Service string
	Methods []db.RPCMethod
}

type packageGroup struct {
	Package  string
	Services []serviceGroup
}

func (m *WorkbenchModel) buildFilteredTree() []packageGroup {
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	pkgMap := make(map[string]map[string][]db.RPCMethod)
	for _, method := range m.methods {
		if q != "" {
			match := strings.Contains(strings.ToLower(method.MethodName), q) ||
				strings.Contains(strings.ToLower(method.ServiceName), q) ||
				strings.Contains(strings.ToLower(method.PackageName), q)
			if !match {
				continue
			}
		}
		pkg := method.PackageName
		if pkg == "" {
			pkg = "default"
		}
		if pkgMap[pkg] == nil {
			pkgMap[pkg] = make(map[string][]db.RPCMethod)
		}
		pkgMap[pkg][method.ServiceName] = append(pkgMap[pkg][method.ServiceName], method)
	}

	pkgs := make([]string, 0, len(pkgMap))
	for p := range pkgMap {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)

	res := make([]packageGroup, 0, len(pkgs))
	for _, p := range pkgs {
		svcMap := pkgMap[p]
		svcs := make([]string, 0, len(svcMap))
		for s := range svcMap {
			svcs = append(svcs, s)
		}
		sort.Strings(svcs)
		sgList := make([]serviceGroup, 0, len(svcs))
		for _, s := range svcs {
			sgList = append(sgList, serviceGroup{
				Service: s,
				Methods: svcMap[s],
			})
		}
		res = append(res, packageGroup{
			Package:  p,
			Services: sgList,
		})
	}
	return res
}
