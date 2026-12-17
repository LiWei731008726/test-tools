package main

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	"grpc-workbench/internal/db"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// newTestWorkbenchDriver 构建绑定临时 SQLite 数据库的无头 Viva 驱动，供 UI 集成测试使用
func newTestWorkbenchDriver(t *testing.T) (*App, *WorkbenchModel, *vivaapp.Driver) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_ui.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	backend := &App{
		sqlDB:       sqlDB,
		projectsDir: filepath.Join(tmpDir, "projects"),
	}
	invalidator := &vivaapp.Invalidator{}
	model := NewWorkbenchModel(backend, nil, invalidator)
	model.prefsPath = filepath.Join(tmpDir, "ui_state.json")
	model.loadInitialData()

	page := ui.NewPage(ui.PageConfig{
		View:        model.page,
		Theme:       &model.theme,
		Invalidator: invalidator,
	})
	cfg := desktop.Configure(page, vivaapp.Config{
		Title:       "Proto API Workbench Test",
		Width:       1360,
		Height:      840,
		Invalidator: invalidator,
	})
	driver, err := vivaapp.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver failed: %v", err)
	}
	t.Cleanup(driver.Close)
	return backend, model, driver
}

func snapshotHasText(snap vivaapp.Snapshot, substr string) bool {
	for _, txt := range snap.Texts {
		if strings.Contains(txt.Value, substr) {
			return true
		}
	}
	return false
}

func clickHitByLabel(t *testing.T, driver *vivaapp.Driver, label string) {
	t.Helper()
	snap := driver.Snapshot()
	for _, h := range snap.Hits {
		if h.Label == label {
			x := h.Bounds.X + h.Bounds.Width/2
			y := h.Bounds.Y + h.Bounds.Height/2
			if err := driver.Click(x, y); err != nil {
				t.Fatalf("Click(%q) failed: %v", label, err)
			}
			return
		}
	}
	t.Fatalf("hit with label %q not found in snapshot", label)
}

func TestVivaWorkbenchEmptyStateAndModals(t *testing.T) {
	_, model, driver := newTestWorkbenchDriver(t)
	snap := driver.Snapshot()
	if !snapshotHasText(snap, "欢迎使用 Proto API Workbench") {
		t.Fatalf("expected welcome title on empty state")
	}

	// 1. 点击“新建项目”打开导入弹窗
	clickHitByLabel(t, driver, "新建项目")
	if !model.showImportModal {
		t.Fatalf("expected showImportModal to be true after clicking 新建项目")
	}
	snap = driver.Snapshot()
	if !snapshotHasText(snap, "项目类型") {
		t.Fatalf("expected import modal fields to be rendered")
	}
	clickHitByLabel(t, driver, "取消")
	if model.showImportModal {
		t.Fatalf("expected import modal to close after clicking 取消")
	}

	// 2. 点击“环境管理”打开环境配置弹窗
	clickHitByLabel(t, driver, "环境管理")
	if !model.showEnvModal {
		t.Fatalf("expected showEnvModal to be true after clicking 环境管理")
	}
	snap = driver.Snapshot()
	if !snapshotHasText(snap, "环境列表") {
		t.Fatalf("expected env modal list to be rendered")
	}
	clickHitByLabel(t, driver, "关闭")
	if model.showEnvModal {
		t.Fatalf("expected env modal to close after clicking 关闭")
	}
}

func TestVivaWorkbenchProtoFlowAndHistoryRestore(t *testing.T) {
	backend, model, driver := newTestWorkbenchDriver(t)

	// 准备测试环境与测试 Proto 项目
	env, err := backend.SaveEnvironment(0, "LocalDev", "127.0.0.1", 50051, false, `{"x-env":"dev"}`, 15)
	if err != nil {
		t.Fatalf("SaveEnvironment failed: %v", err)
	}

	protoContent := `syntax = "proto3";
package demo.v1;
service Greeter {
  rpc SayHello (HelloRequest) returns (HelloReply);
}
message HelloRequest {
  string name = 1;
}
message HelloReply {
  string message = 1;
}`
	b64 := base64.StdEncoding.EncodeToString([]byte(protoContent))
	proj, err := backend.ImportProtoProject("DemoGRPC", "greeter.proto", b64, "v1.0.0")
	if err != nil {
		t.Fatalf("ImportProtoProject failed: %v", err)
	}

	model.loadInitialData()
	model.selectProject(proj.ID)
	model.selectEnv(env.ID)
	if err := driver.Paint(); err != nil {
		t.Fatalf("Paint failed: %v", err)
	}

	snap := driver.Snapshot()
	if !snapshotHasText(snap, "demo.v1") || !snapshotHasText(snap, "Greeter") || !snapshotHasText(snap, "SayHello") {
		t.Fatalf("expected package/service/method in sidebar tree")
	}

	// 点击方法节点，验证模板自动生成
	clickHitByLabel(t, driver, "SayHello")
	if model.selectedMethodID == 0 {
		t.Fatalf("expected selectedMethodID to be non-zero")
	}
	if !strings.Contains(model.requestBody, "name") {
		t.Fatalf("expected request template to contain 'name', got: %s", model.requestBody)
	}

	// 打开批量配置弹窗与保存样例弹窗
	clickHitByLabel(t, driver, "批量请求")
	if !model.showBatchModal {
		t.Fatalf("expected showBatchModal to be true")
	}
	clickHitByLabel(t, driver, "取消")

	clickHitByLabel(t, driver, "保存样例")
	if !model.showSaveExampleModal {
		t.Fatalf("expected showSaveExampleModal to be true")
	}
	clickHitByLabel(t, driver, "取消")

	// 插入历史记录并测试点击还原
	_, err = db.InsertCallHistory(backend.sqlDB, &db.CallHistory{
		MethodID:      model.selectedMethodID,
		EnvironmentID: env.ID,
		RequestJSON:   `{"name":"restored"}`,
		MetadataJSON:  `{"x-test":"1"}`,
		ResponseJSON:  `{"message":"hello restored"}`,
		GRPCStatus:    "OK",
		ElapsedMS:     12,
	})
	if err != nil {
		t.Fatalf("InsertCallHistory failed: %v", err)
	}
	model.refreshHistory()
	if err := driver.Paint(); err != nil {
		t.Fatalf("Paint failed: %v", err)
	}

	clickHitByLabel(t, driver, "历史记录 SayHello")
	if !strings.Contains(model.requestBody, "restored") || model.responseStatus != "OK" {
		t.Fatalf("expected history restore to update requestBody and responseStatus")
	}
}

func TestVivaWorkbenchSyntaxHighlightAndThemeToggle(t *testing.T) {
	backend, model, driver := newTestWorkbenchDriver(t)

	_, err := backend.SaveEnvironment(0, "LocalDev", "127.0.0.1", 50051, false, `{}`, 15)
	if err != nil {
		t.Fatalf("SaveEnvironment failed: %v", err)
	}
	protoContent := `syntax = "proto3";
package demo.v1;
service Greeter {
  rpc SayHello (HelloRequest) returns (HelloReply);
}
message HelloRequest {
  string name = 1;
  int32 count = 2;
}
message HelloReply {
  string message = 1;
}`
	proj, err := backend.ImportProtoProject("DemoHighlight", "greeter.proto", base64.StdEncoding.EncodeToString([]byte(protoContent)), "v1.0.0")
	if err != nil {
		t.Fatalf("ImportProtoProject failed: %v", err)
	}

	model.loadInitialData()
	model.selectProject(proj.ID)
	if err := driver.Paint(); err != nil {
		t.Fatalf("Paint failed: %v", err)
	}

	clickHitByLabel(t, driver, "SayHello")
	model.responseStatus = "OK"
	model.responseBody = "{\n  \"message\": \"hello\",\n  \"ok\": true\n}"
	if err := driver.Paint(); err != nil {
		t.Fatalf("Paint after response failed: %v", err)
	}

	// 验证代码编辑器渲染出了多种语法高亮颜色（Key / String / Brace 等）
	snap := driver.Snapshot()
	darkColors := make(map[gfx.Color]bool)
	for _, txt := range snap.Texts {
		if strings.Contains(txt.Value, `"name"`) || strings.Contains(txt.Value, `"message"`) {
			for _, run := range snap.TextRuns(txt) {
				darkColors[run.Color] = true
			}
		}
	}
	if len(darkColors) < 3 {
		t.Fatalf("expected >= 3 distinct syntax highlight colors in codeeditor, got %d", len(darkColors))
	}

	// 切换主题后验证配色刷新
	wasDark := model.darkTheme
	toggleLabel := "浅色"
	if !wasDark {
		toggleLabel = "深色"
	}
	clickHitByLabel(t, driver, toggleLabel)
	if model.darkTheme == wasDark {
		t.Fatalf("expected theme to toggle from dark=%v", wasDark)
	}
	if err := driver.Paint(); err != nil {
		t.Fatalf("Paint after theme toggle failed: %v", err)
	}
	snapLight := driver.Snapshot()
	if !snapshotHasText(snapLight, "JSON") {
		t.Fatalf("expected JSON validation badge to appear in toolbar")
	}
}
