package db

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
)

func TestInitDBIdempotentAndLegacyUpgrade(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "legacy.db")

	// 1. 先创建不含新列与新表的旧版库
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	legacyDDL := []string{
		`CREATE TABLE proto_projects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			source_type TEXT NOT NULL,
			root_path TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE rpc_methods (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL,
			package_name TEXT NOT NULL,
			service_name TEXT NOT NULL,
			method_name TEXT NOT NULL,
			request_type TEXT NOT NULL,
			response_type TEXT NOT NULL,
			client_streaming INTEGER NOT NULL DEFAULT 0,
			server_streaming INTEGER NOT NULL DEFAULT 0
		);`,
	}
	for _, q := range legacyDDL {
		if _, err := rawDB.Exec(q); err != nil {
			t.Fatalf("failed to seed legacy schema: %v", err)
		}
	}
	rawDB.Close()

	// 2. 两次调用 InitDB 验证幂等升级
	for i := 0; i < 2; i++ {
		sqlDB, err := InitDB(dbPath)
		if err != nil {
			t.Fatalf("InitDB attempt %d failed: %v", i+1, err)
		}
		// 验证新表存在
		var cnt int
		if err := sqlDB.QueryRow("SELECT COUNT(*) FROM project_versions").Scan(&cnt); err != nil {
			sqlDB.Close()
			t.Fatalf("project_versions table missing after InitDB: %v", err)
		}
		if err := sqlDB.QueryRow("SELECT COUNT(*) FROM project_version_files").Scan(&cnt); err != nil {
			sqlDB.Close()
			t.Fatalf("project_version_files table missing after InitDB: %v", err)
		}
		sqlDB.Close()
	}
}

func TestVersionLifecycleAndMethodSoftSync(t *testing.T) {
	tempDir := t.TempDir()
	sqlDB, err := InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer sqlDB.Close()

	// 插入测试项目
	projID, err := InsertProject(sqlDB, &ProtoProject{
		Name:        "OrderSvc",
		SourceType:  "single",
		RootPath:    "",
		ProjectType: "grpc",
	})
	if err != nil {
		t.Fatalf("InsertProject failed: %v", err)
	}

	// 事务 1：生成默认毫秒时间戳版本号
	tx1, err := sqlDB.Begin()
	if err != nil {
		t.Fatalf("Begin tx1 failed: %v", err)
	}
	v1Name, err := ResolveVersionNameTx(tx1, projID, "")
	if err != nil {
		tx1.Rollback()
		t.Fatalf("ResolveVersionNameTx empty failed: %v", err)
	}
	if _, err := strconv.ParseInt(v1Name, 10, 64); err != nil {
		tx1.Rollback()
		t.Fatalf("expected numeric millisecond timestamp, got %q", v1Name)
	}

	v1ID, err := InsertProjectVersionTx(tx1, &ProjectVersion{
		ProjectID:           projID,
		Version:             v1Name,
		SourceType:          "single",
		SourceName:          "order.proto",
		MethodsSnapshotJSON: "[]",
		FileCount:           1,
		MethodCount:         2,
	})
	if err != nil {
		tx1.Rollback()
		t.Fatalf("InsertProjectVersionTx v1 failed: %v", err)
	}
	if err := InsertVersionFilesTx(tx1, []ProjectVersionFile{
		{
			ProjectID:    projID,
			VersionID:    v1ID,
			RelativePath: "order.proto",
			Content:      "syntax = \"proto3\";",
			ContentHash:  "hash1",
			HasService:   true,
		},
	}); err != nil {
		tx1.Rollback()
		t.Fatalf("InsertVersionFilesTx v1 failed: %v", err)
	}
	v1Methods := []RPCMethod{
		{PackageName: "order", ServiceName: "OrderSvc", MethodName: "Create", RequestType: "order.CreateReq", ResponseType: "order.CreateRsp"},
		{PackageName: "order", ServiceName: "OrderSvc", MethodName: "Cancel", RequestType: "order.CancelReq", ResponseType: "order.CancelRsp"},
	}
	if err := SyncProjectMethodsTx(tx1, projID, v1Methods); err != nil {
		tx1.Rollback()
		t.Fatalf("SyncProjectMethodsTx v1 failed: %v", err)
	}
	if _, err := tx1.Exec("UPDATE proto_projects SET current_version_id = ? WHERE id = ?", v1ID, projID); err != nil {
		tx1.Rollback()
		t.Fatalf("update current_version_id v1 failed: %v", err)
	}
	if err := tx1.Commit(); err != nil {
		t.Fatalf("commit tx1 failed: %v", err)
	}

	// 为 Cancel 方法添加样例与调用历史
	methodsV1, err := GetMethods(sqlDB, projID)
	if err != nil || len(methodsV1) != 2 {
		t.Fatalf("expected 2 active methods, got %d (err=%v)", len(methodsV1), err)
	}
	var cancelMethodID int64
	for _, m := range methodsV1 {
		if m.MethodName == "Cancel" {
			cancelMethodID = m.ID
		}
	}
	if _, err := InsertExample(sqlDB, &RequestExample{
		MethodID:        cancelMethodID,
		Name:            "Cancel Preset",
		RequestJSON:     `{"id":1}`,
		BatchResultJSON: `{"total_requests":5,"success_count":5}`,
	}); err != nil {
		t.Fatalf("InsertExample failed: %v", err)
	}
	if _, err := InsertCallHistory(sqlDB, &CallHistory{
		MethodID:      cancelMethodID,
		EnvironmentID: 1,
		RequestJSON:   `{"id":1}`,
		MetadataJSON:  "{}",
		ResponseJSON:  `{"total_requests":5}`,
		GRPCStatus:    "OK",
		ElapsedMS:     12,
		IsBatch:       true,
		BatchSummary:  "5/5 成功 · QPS 100.0 · Avg 10ms",
	}); err != nil {
		t.Fatalf("InsertCallHistory failed: %v", err)
	}
	historiesCheck, err := GetCallHistory(sqlDB, projID, 1, "", 10)
	if err != nil || len(historiesCheck) != 1 || !historiesCheck[0].IsBatch || historiesCheck[0].BatchSummary == "" {
		t.Fatalf("expected batch history fields preserved, got: %+v (err=%v)", historiesCheck, err)
	}

	// 事务 2：更新至自定义版本号 v2.0.0（移除 Cancel，新增 Query）
	tx2, err := sqlDB.Begin()
	if err != nil {
		t.Fatalf("Begin tx2 failed: %v", err)
	}
	// 同名校验应拦截 v1Name
	if _, err := ResolveVersionNameTx(tx2, projID, v1Name); err == nil {
		tx2.Rollback()
		t.Fatalf("expected duplicate version error for %q", v1Name)
	}
	tx2.Rollback()
	tx2, _ = sqlDB.Begin()
	v2Name, err := ResolveVersionNameTx(tx2, projID, "v2.0.0")
	if err != nil || v2Name != "v2.0.0" {
		tx2.Rollback()
		t.Fatalf("expected v2.0.0, got %q (err=%v)", v2Name, err)
	}
	v2ID, err := InsertProjectVersionTx(tx2, &ProjectVersion{
		ProjectID:           projID,
		Version:             v2Name,
		SourceType:          "single",
		SourceName:          "order_v2.proto",
		MethodsSnapshotJSON: "[]",
		FileCount:           1,
		MethodCount:         2,
	})
	if err != nil {
		tx2.Rollback()
		t.Fatalf("InsertProjectVersionTx v2 failed: %v", err)
	}
	v2Methods := []RPCMethod{
		{PackageName: "order", ServiceName: "OrderSvc", MethodName: "Create", RequestType: "order.CreateReq", ResponseType: "order.CreateRsp"},
		{PackageName: "order", ServiceName: "OrderSvc", MethodName: "Query", RequestType: "order.QueryReq", ResponseType: "order.QueryRsp"},
	}
	if err := SyncProjectMethodsTx(tx2, projID, v2Methods); err != nil {
		tx2.Rollback()
		t.Fatalf("SyncProjectMethodsTx v2 failed: %v", err)
	}
	if _, err := tx2.Exec("UPDATE proto_projects SET current_version_id = ? WHERE id = ?", v2ID, projID); err != nil {
		tx2.Rollback()
		t.Fatalf("update current_version_id v2 failed: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatalf("commit tx2 failed: %v", err)
	}

	// 验证 v2 下仅 2 个激活方法且 Cancel 样例不在当前可见样例列表中，但数据库并未级联删除
	examplesV2, err := GetProjectExamples(sqlDB, projID)
	if err != nil {
		t.Fatalf("GetProjectExamples v2 failed: %v", err)
	}
	if len(examplesV2) != 0 {
		t.Fatalf("expected 0 active examples in v2, got %d", len(examplesV2))
	}
	examplesDirect, err := GetExamples(sqlDB, cancelMethodID)
	if err != nil || len(examplesDirect) != 1 {
		t.Fatalf("expected Cancel example preserved in DB, got %d (err=%v)", len(examplesDirect), err)
	}

	// 切回 v1 后样例应重新激活可见
	tx3, _ := sqlDB.Begin()
	if err := SyncProjectMethodsTx(tx3, projID, v1Methods); err != nil {
		tx3.Rollback()
		t.Fatalf("SyncProjectMethodsTx rollback failed: %v", err)
	}
	_, _ = tx3.Exec("UPDATE proto_projects SET current_version_id = ? WHERE id = ?", v1ID, projID)
	if err := tx3.Commit(); err != nil {
		t.Fatalf("commit tx3 failed: %v", err)
	}
	examplesBackV1, err := GetProjectExamples(sqlDB, projID)
	if err != nil || len(examplesBackV1) != 1 {
		t.Fatalf("expected 1 active example after switching back to v1, got %d (err=%v)", len(examplesBackV1), err)
	}

	// 测试修改版本号与重名校验
	if _, err := RenameProjectVersion(sqlDB, projID, v2ID, v1Name); err == nil {
		t.Fatalf("expected duplicate rename error")
	}
	renamedV2, err := RenameProjectVersion(sqlDB, projID, v2ID, "v2.0.1-hotfix")
	if err != nil || renamedV2.Version != "v2.0.1-hotfix" {
		t.Fatalf("RenameProjectVersion failed: %v", err)
	}

	// 测试删除保护：不允许删除当前激活版本 v1ID，允许删除非当前版本 v2ID
	if err := DeleteProjectVersion(sqlDB, projID, v1ID); err == nil {
		t.Fatalf("expected error deleting current active version")
	}
	if err := DeleteProjectVersion(sqlDB, projID, v2ID); err != nil {
		t.Fatalf("DeleteProjectVersion non-current failed: %v", err)
	}

	versions, err := GetProjectVersions(sqlDB, projID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("expected 1 remaining version, got %d (err=%v)", len(versions), err)
	}
}
