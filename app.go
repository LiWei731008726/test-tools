package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"grpc-workbench/internal/db"
	"grpc-workbench/internal/grpc"
	"grpc-workbench/internal/proto"
	"grpc-workbench/internal/restful"
	"grpc-workbench/internal/soap"

	"github.com/google/uuid"
	vivaapp "github.com/vivaui/viva/app"
)

// App 后端业务核心结构，管理数据库、各协议请求与 Viva 运行时回调
type App struct {
	ctx              context.Context
	sqlDB            *sql.DB
	projectsDir      string
	reallyExit       bool
	instanceListener net.Listener
	batchMu          sync.Mutex
	batchCancel      context.CancelFunc

	// 运行时 UI 回调（由 Viva 主界面或单元测试注入）
	openFileFn      func(title string) (string, error)
	openDirFn       func(title string) (string, error)
	saveFileFn      func(title, defaultFilename string) (string, error)
	onBatchProgress func(ev BatchProgressEvent)
	onShowWindow    func()
	onQuitApp       func()
}

// NewApp 创建后端应用实例
func NewApp() *App {
	return &App{}
}

// startup 初始化数据库连接、迁移历史项目并设置项目目录
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// 初始化数据库
	dbPath, err := db.GetDBPath()
	if err != nil {
		fmt.Printf("[ERROR] Failed to get DB path: %v\n", err)
		return
	}

	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		fmt.Printf("[ERROR] Failed to initialize DB: %v\n", err)
		return
	}
	a.sqlDB = sqlDB

	// 启动时自动迁移历史磁盘/旧版项目到数据库版本体系
	a.migrateLegacyProjectsToDB()

	// 初始化项目文件目录
	projDir, err := db.GetProjectsDir()
	if err != nil {
		fmt.Printf("[ERROR] Failed to get projects dir: %v\n", err)
		return
	}
	a.projectsDir = projDir
	fmt.Printf("[INFO] Backend initialized successfully, db=%s\n", dbPath)
}

// shutdown is called when the app closes
func (a *App) shutdown(ctx context.Context) {
	a.batchMu.Lock()
	if a.batchCancel != nil {
		a.batchCancel()
		a.batchCancel = nil
	}
	a.batchMu.Unlock()

	if a.instanceListener != nil {
		a.instanceListener.Close()
	}
	if a.sqlDB != nil {
		a.sqlDB.Close()
	}
	_ = os.Remove(getLockFilePath())
}

// GetProtoProjects returns all imported projects
func (a *App) GetProtoProjects() ([]db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetProjects(a.sqlDB)
}

// DeleteProtoProject deletes a project and its files
func (a *App) DeleteProtoProject(id int64) error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	p, err := db.GetProject(a.sqlDB, id)
	if err != nil {
		return err
	}
	versionIDs, _ := db.GetProjectVersionIDs(a.sqlDB, id)

	// Delete from DB (which cascade deletes versions, version files, methods, call history, examples)
	if err := db.DeleteProject(a.sqlDB, id); err != nil {
		return err
	}
	for _, vid := range versionIDs {
		proto.InvalidateVersionCache(vid)
	}
	fmt.Printf("[INFO] Deleted project id=%d name=%q\n", id, p.Name)

	// 兼容清理可能遗留的本地磁盘目录
	if p.RootPath != "" {
		cleanedPath := filepath.FromSlash(p.RootPath)
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(cleanedPath); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return nil
}

// loadProjectVersionProtoFiles 从数据库加载项目当前激活版本的 .proto 源码文件集合
func (a *App) loadProjectVersionProtoFiles(proj *db.ProtoProject) (int64, []proto.ProtoSourceFile, error) {
	if proj == nil {
		return 0, nil, fmt.Errorf("project is nil")
	}
	if proj.CurrentVersionID <= 0 {
		return 0, nil, fmt.Errorf("project %q has no active version in database", proj.Name)
	}
	dbFiles, err := db.GetVersionFiles(a.sqlDB, proj.CurrentVersionID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to load proto files from database: %w", err)
	}
	if len(dbFiles) == 0 {
		return 0, nil, fmt.Errorf("no proto source files found in database for project %q version_id=%d", proj.Name, proj.CurrentVersionID)
	}
	files := make([]proto.ProtoSourceFile, 0, len(dbFiles))
	for _, f := range dbFiles {
		files = append(files, proto.ProtoSourceFile{
			RelativePath: f.RelativePath,
			Content:      f.Content,
			ContentHash:  f.ContentHash,
			HasService:   f.HasService,
		})
	}
	return proj.CurrentVersionID, files, nil
}

// saveNewProtoVersionTx 在事务中保存新的 Proto 版本及其源码文件，并同步当前激活方法
func saveNewProtoVersionTx(
	tx *sql.Tx,
	projectID int64,
	requestedVersion string,
	sourceType string,
	sourceName string,
	files []proto.ProtoSourceFile,
	methods []db.RPCMethod,
) (int64, string, error) {
	versionStr, err := db.ResolveVersionNameTx(tx, projectID, requestedVersion)
	if err != nil {
		return 0, "", err
	}

	snapshotBytes, err := json.Marshal(methods)
	if err != nil {
		return 0, "", fmt.Errorf("failed to marshal methods snapshot: %w", err)
	}

	versionID, err := db.InsertProjectVersionTx(tx, &db.ProjectVersion{
		ProjectID:           projectID,
		Version:             versionStr,
		SourceType:          sourceType,
		SourceName:          sourceName,
		MethodsSnapshotJSON: string(snapshotBytes),
		FileCount:           len(files),
		MethodCount:         len(methods),
	})
	if err != nil {
		return 0, "", fmt.Errorf("failed to insert project version: %w", err)
	}

	dbFiles := make([]db.ProjectVersionFile, 0, len(files))
	for _, f := range files {
		dbFiles = append(dbFiles, db.ProjectVersionFile{
			ProjectID:    projectID,
			VersionID:    versionID,
			RelativePath: f.RelativePath,
			Content:      f.Content,
			ContentHash:  f.ContentHash,
			HasService:   f.HasService,
		})
	}
	if err := db.InsertVersionFilesTx(tx, dbFiles); err != nil {
		return 0, "", fmt.Errorf("failed to insert version proto files: %w", err)
	}

	if err := db.SyncProjectMethodsTx(tx, projectID, methods); err != nil {
		return 0, "", fmt.Errorf("failed to sync rpc methods: %w", err)
	}

	if _, err := tx.Exec("UPDATE proto_projects SET source_type = ?, root_path = '', current_version_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		sourceType, versionID, projectID); err != nil {
		return 0, "", fmt.Errorf("failed to update project current version: %w", err)
	}

	return versionID, versionStr, nil
}

// saveNewRestfulVersionTx 在事务中保存新的 RESTful 版本快照及原始文件内容
func saveNewRestfulVersionTx(
	tx *sql.Tx,
	projectID int64,
	requestedVersion string,
	sourceType string,
	sourceName string,
	rawData []byte,
	methods []db.RPCMethod,
) (int64, string, error) {
	versionStr, err := db.ResolveVersionNameTx(tx, projectID, requestedVersion)
	if err != nil {
		return 0, "", err
	}

	snapshotBytes, err := json.Marshal(methods)
	if err != nil {
		return 0, "", fmt.Errorf("failed to marshal methods snapshot: %w", err)
	}

	versionID, err := db.InsertProjectVersionTx(tx, &db.ProjectVersion{
		ProjectID:           projectID,
		Version:             versionStr,
		SourceType:          sourceType,
		SourceName:          sourceName,
		RawContent:          rawData,
		MethodsSnapshotJSON: string(snapshotBytes),
		FileCount:           1,
		MethodCount:         len(methods),
	})
	if err != nil {
		return 0, "", fmt.Errorf("failed to insert restful project version: %w", err)
	}

	if err := db.SyncProjectMethodsTx(tx, projectID, methods); err != nil {
		return 0, "", fmt.Errorf("failed to sync restful methods: %w", err)
	}

	if _, err := tx.Exec("UPDATE proto_projects SET source_type = ?, root_path = '', current_version_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		sourceType, versionID, projectID); err != nil {
		return 0, "", fmt.Errorf("failed to update restful project current version: %w", err)
	}

	return versionID, versionStr, nil
}

// convertSOAPOpsToRPCMethods 将解析出的 SOAP 操作列表转换为统一的 RPCMethod 结构，
// 并返回按方法三元组键索引的预设样例映射，确保重名方法追加版本后缀时样例仍能精确对齐。
func convertSOAPOpsToRPCMethods(ops []soap.ParsedOperation) ([]db.RPCMethod, map[string][]soap.ParsedExample) {
	methods := make([]db.RPCMethod, 0, len(ops))
	examplesByMethod := make(map[string][]soap.ParsedExample)
	seen := make(map[string]bool, len(ops))
	for _, op := range ops {
		svcGroup := strings.TrimSpace(op.ServiceName)
		if svcGroup == "" {
			svcGroup = "SOAPService"
		}
		epPath := strings.TrimSpace(op.EndpointPath)
		if epPath == "" {
			epPath = "/"
		}
		opName := strings.TrimSpace(op.OperationName)
		if opName == "" {
			opName = "SOAPOperation"
		}
		ver := soap.NormalizeSOAPVersion(op.SOAPVersion)

		// 若同一组与路径下存在同名操作但协议版本不同（如 1.1 与 1.2 共存同一 path），通过后缀区分避免方法覆盖
		uniqueMethodName := opName
		key := svcGroup + "|" + epPath + "|" + uniqueMethodName
		if seen[key] {
			suffix := "1.1"
			if ver == soap.VersionSOAP12 {
				suffix = "1.2"
			}
			uniqueMethodName = fmt.Sprintf("%s (%s)", opName, suffix)
			key = svcGroup + "|" + epPath + "|" + uniqueMethodName
			if seen[key] {
				// 若同一接口在同目录同路径下重复出现，仅追加其附带的预设样例
				if len(op.Examples) > 0 {
					examplesByMethod[key] = append(examplesByMethod[key], op.Examples...)
				}
				continue
			}
		}
		seen[key] = true

		if len(op.Examples) > 0 {
			examplesByMethod[key] = append(examplesByMethod[key], op.Examples...)
		}

		metaJSON := soap.MarshalMethodMeta(soap.MethodMeta{
			SOAPAction:      op.SOAPAction,
			Namespace:       op.Namespace,
			EndpointURL:     op.EndpointURL,
			RequestTemplate: op.RequestTemplate,
			ContentType:     op.ContentType,
		})

		methods = append(methods, db.RPCMethod{
			PackageName:  svcGroup,
			ServiceName:  epPath,
			MethodName:   uniqueMethodName,
			RequestType:  ver,
			ResponseType: metaJSON,
		})
	}
	return methods, examplesByMethod
}

// syncSOAPExamplesTx 在事务中将解析出的 SOAP 用例幂等写入 request_examples 表
func syncSOAPExamplesTx(tx *sql.Tx, projectID int64, examplesByMethod map[string][]soap.ParsedExample) (int, error) {
	if len(examplesByMethod) == 0 {
		return 0, nil
	}

	rows, err := tx.Query(`SELECT id, package_name, service_name, method_name FROM rpc_methods WHERE project_id = ? AND is_active = 1`, projectID)
	if err != nil {
		return 0, err
	}
	methodIDMap := make(map[string]int64)
	for rows.Next() {
		var id int64
		var pkg, svc, mth string
		if scanErr := rows.Scan(&id, &pkg, &svc, &mth); scanErr != nil {
			rows.Close()
			return 0, scanErr
		}
		methodIDMap[pkg+"|"+svc+"|"+mth] = id
	}
	rows.Close()

	selectStmt, err := tx.Prepare(`SELECT id FROM request_examples WHERE method_id = ? AND name = ?`)
	if err != nil {
		return 0, err
	}
	defer selectStmt.Close()

	insertStmt, err := tx.Prepare(`INSERT INTO request_examples (method_id, name, request_json, metadata_json, response_example_json, batch_result_json, created_at, updated_at) VALUES (?, ?, ?, ?, '', '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	if err != nil {
		return 0, err
	}
	defer insertStmt.Close()

	updateStmt, err := tx.Prepare(`UPDATE request_examples SET request_json = ?, metadata_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`)
	if err != nil {
		return 0, err
	}
	defer updateStmt.Close()

	importedCount := 0
	for key, exList := range examplesByMethod {
		methodID, ok := methodIDMap[key]
		if !ok {
			continue
		}
		for _, ex := range exList {
			metaJSON := strings.TrimSpace(ex.MetadataJSON)
			if metaJSON == "" {
				metaJSON = "{}"
			}
			var existingID int64
			err := selectStmt.QueryRow(methodID, ex.Name).Scan(&existingID)
			if err == sql.ErrNoRows {
				if _, execErr := insertStmt.Exec(methodID, ex.Name, ex.RequestBody, metaJSON); execErr != nil {
					return 0, execErr
				}
				importedCount++
			} else if err == nil {
				if _, execErr := updateStmt.Exec(ex.RequestBody, metaJSON, existingID); execErr != nil {
					return 0, execErr
				}
				importedCount++
			} else {
				return 0, err
			}
		}
	}
	return importedCount, nil
}

// saveNewSOAPVersionTx 在事务中保存新的 SOAP 版本快照、多文件源码（如有）并同步方法列表与预设样例
func saveNewSOAPVersionTx(
	tx *sql.Tx,
	projectID int64,
	requestedVersion string,
	sourceType string,
	sourceName string,
	rawData []byte,
	files []soap.SOAPSourceFile,
	methods []db.RPCMethod,
	examplesByMethod map[string][]soap.ParsedExample,
) (int64, string, int, error) {
	versionStr, err := db.ResolveVersionNameTx(tx, projectID, requestedVersion)
	if err != nil {
		return 0, "", 0, err
	}

	snapshotBytes, err := json.Marshal(methods)
	if err != nil {
		return 0, "", 0, fmt.Errorf("failed to marshal soap methods snapshot: %w", err)
	}

	fileCount := len(files)
	if fileCount == 0 {
		fileCount = 1
	}

	versionID, err := db.InsertProjectVersionTx(tx, &db.ProjectVersion{
		ProjectID:           projectID,
		Version:             versionStr,
		SourceType:          sourceType,
		SourceName:          sourceName,
		RawContent:          rawData,
		MethodsSnapshotJSON: string(snapshotBytes),
		FileCount:           fileCount,
		MethodCount:         len(methods),
	})
	if err != nil {
		return 0, "", 0, fmt.Errorf("failed to insert soap project version: %w", err)
	}

	if len(files) > 0 {
		dbFiles := make([]db.ProjectVersionFile, 0, len(files))
		for _, f := range files {
			dbFiles = append(dbFiles, db.ProjectVersionFile{
				ProjectID:    projectID,
				VersionID:    versionID,
				RelativePath: f.RelativePath,
				Content:      f.Content,
				ContentHash:  f.ContentHash,
				HasService:   strings.HasSuffix(strings.ToLower(f.RelativePath), ".wsdl"),
			})
		}
		if err := db.InsertVersionFilesTx(tx, dbFiles); err != nil {
			return 0, "", 0, fmt.Errorf("failed to insert soap version files: %w", err)
		}
	}

	if err := db.SyncProjectMethodsTx(tx, projectID, methods); err != nil {
		return 0, "", 0, fmt.Errorf("failed to sync soap methods: %w", err)
	}

	exampleCount, err := syncSOAPExamplesTx(tx, projectID, examplesByMethod)
	if err != nil {
		return 0, "", 0, fmt.Errorf("failed to sync soap examples: %w", err)
	}

	if _, err := tx.Exec("UPDATE proto_projects SET source_type = ?, root_path = '', current_version_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		sourceType, versionID, projectID); err != nil {
		return 0, "", 0, fmt.Errorf("failed to update soap project current version: %w", err)
	}

	return versionID, versionStr, exampleCount, nil
}

// ImportProtoProject handles decoding, saving to DB, and parsing a proto project in memory
func (a *App) ImportProtoProject(projectName string, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 file data: %w", err)
	}

	sourceType, files, examplesJSON, err := proto.ExtractProtoFilesFromUpload(fileName, data)
	if err != nil {
		return nil, err
	}

	_, methods, err := proto.ParseProtoFilesFromMemory(files)
	if err != nil {
		return nil, err
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, ?, '', 'grpc', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		projectName, sourceType)
	if err != nil {
		return nil, err
	}
	projectID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	versionID, verStr, err := saveNewProtoVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), files, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Imported proto project id=%d name=%q version=%q (id=%d) files=%d methods=%d\n",
		projectID, projectName, verStr, versionID, len(files), len(methods))

	if strings.TrimSpace(examplesJSON) != "" {
		_, _ = a.ImportProjectExamples(projectID, examplesJSON)
	}

	return db.GetProject(a.sqlDB, projectID)
}

// UpdateProtoProject updates an existing proto project by saving a new version snapshot into DB
// while preserving method IDs of matching methods and retaining historical versions.
func (a *App) UpdateProtoProject(projectID int64, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 file data: %w", err)
	}

	sourceType, files, examplesJSON, err := proto.ExtractProtoFilesFromUpload(fileName, data)
	if err != nil {
		return nil, fmt.Errorf("failed to extract new proto files: %w", err)
	}

	_, methods, err := proto.ParseProtoFilesFromMemory(files)
	if err != nil {
		return nil, fmt.Errorf("failed to parse new proto files: %w", err)
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	versionID, verStr, err := saveNewProtoVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), files, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Updated proto project id=%d name=%q new_version=%q (id=%d) files=%d methods=%d\n",
		projectID, proj.Name, verStr, versionID, len(files), len(methods))

	if strings.TrimSpace(examplesJSON) != "" {
		_, _ = a.ImportProjectExamples(projectID, examplesJSON)
	}

	// 若之前还残留旧磁盘目录则顺便清理
	if proj.RootPath != "" {
		cleanedPath := filepath.FromSlash(proj.RootPath)
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(cleanedPath); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	return db.GetProject(a.sqlDB, projectID)
}

// GetRPCMethods returns methods for a project
func (a *App) GetRPCMethods(projectID int64) ([]db.RPCMethod, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetMethods(a.sqlDB, projectID)
}

// GenerateRequestTemplate returns default JSON skeleton for a method
func (a *App) GenerateRequestTemplate(methodID int64) (string, error) {
	if a.sqlDB == nil {
		return "", fmt.Errorf("database not initialized")
	}
	m, err := db.GetMethod(a.sqlDB, methodID)
	if err != nil {
		return "", err
	}
	proj, err := db.GetProject(a.sqlDB, m.ProjectID)
	if err != nil {
		return "", err
	}
	if proj.ProjectType == "restful" {
		if m.RequestType == "form-data" {
			return `[
  { "key": "field1", "value": "value1", "type": "text" }
]`, nil
		} else if m.RequestType == "file" {
			return `[
  { "key": "file1", "value": "", "type": "file" }
]`, nil
		} else {
			return `{
  
}`, nil
		}
	}
	if proj.ProjectType == "soap" {
		meta := soap.UnmarshalMethodMeta(m.ResponseType)
		if strings.TrimSpace(meta.RequestTemplate) != "" {
			return meta.RequestTemplate, nil
		}
		return soap.BuildDefaultEnvelope(m.RequestType, m.MethodName, meta.Namespace), nil
	}
	versionID, files, err := a.loadProjectVersionProtoFiles(proj)
	if err != nil {
		return "", err
	}
	return proto.GenerateRequestTemplateFromFiles(versionID, files, m.PackageName, m.ServiceName, m.MethodName)
}

// GetEnvironments returns all environments
func (a *App) GetEnvironments() ([]db.Environment, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetEnvironments(a.sqlDB)
}

// SaveEnvironment inserts or updates an environment
func (a *App) SaveEnvironment(id int64, name string, host string, port int, tlsEnabled bool, metadataJSON string, timeoutSec int) (*db.Environment, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	env := &db.Environment{
		ID:           id,
		Name:         name,
		Host:         host,
		Port:         port,
		TLSEnabled:   tlsEnabled,
		MetadataJSON: metadataJSON,
		TimeoutSec:   timeoutSec,
	}
	if id > 0 {
		err := db.UpdateEnvironment(a.sqlDB, env)
		if err != nil {
			return nil, err
		}
	} else {
		newID, err := db.InsertEnvironment(a.sqlDB, env)
		if err != nil {
			return nil, err
		}
		env.ID = newID
	}
	return env, nil
}

// DeleteEnvironment deletes an environment
func (a *App) DeleteEnvironment(id int64) error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	return db.DeleteEnvironment(a.sqlDB, id)
}

// GetExamples returns all examples saved for a method
func (a *App) GetExamples(methodID int64) ([]db.RequestExample, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetExamples(a.sqlDB, methodID)
}

// GetProjectExamples returns all examples saved for all methods in a project
func (a *App) GetProjectExamples(projectID int64) ([]db.RequestExample, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetProjectExamples(a.sqlDB, projectID)
}

// SaveExample inserts or updates a request example (including optional batch result snapshot)
func (a *App) SaveExample(id int64, methodID int64, name string, requestJSON string, metadataJSON string, responseExampleJSON string, batchResultJSON string) (*db.RequestExample, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	ex := &db.RequestExample{
		ID:                  id,
		MethodID:            methodID,
		Name:                name,
		RequestJSON:         requestJSON,
		MetadataJSON:        metadataJSON,
		ResponseExampleJSON: responseExampleJSON,
		BatchResultJSON:     batchResultJSON,
	}
	if id > 0 {
		err := db.UpdateExample(a.sqlDB, ex)
		if err != nil {
			return nil, err
		}
		fmt.Printf("[INFO] Updated request example id=%d method_id=%d name=%q has_batch=%v\n", id, methodID, name, strings.TrimSpace(batchResultJSON) != "")
	} else {
		newID, err := db.InsertExample(a.sqlDB, ex)
		if err != nil {
			return nil, err
		}
		ex.ID = newID
		fmt.Printf("[INFO] Created request example id=%d method_id=%d name=%q has_batch=%v\n", newID, methodID, name, strings.TrimSpace(batchResultJSON) != "")
	}
	return ex, nil
}

// DeleteExample deletes an example
func (a *App) DeleteExample(id int64) error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	return db.DeleteExample(a.sqlDB, id)
}

var templateRegex = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_\-]+)\s*\}\}`)

func renderTemplate(input string, envVars map[string]string) string {
	return renderTemplateWithSeq(input, envVars, 0)
}

// renderTemplateWithSeq 渲染请求模板占位符，支持环境变量以及批量调用中的 {{uuid}}、{{seq}}、{{index}}、{{timestamp}}
func renderTemplateWithSeq(input string, envVars map[string]string, seq int) string {
	return templateRegex.ReplaceAllStringFunc(input, func(match string) string {
		submatches := templateRegex.FindStringSubmatch(match)
		if len(submatches) < 2 {
			return match
		}
		varName := strings.TrimSpace(submatches[1])
		lowerName := strings.ToLower(varName)

		// 1. 内置动态占位符
		if lowerName == "uuid" {
			return uuid.New().String()
		}
		if seq > 0 && (lowerName == "seq" || lowerName == "index") {
			return strconv.Itoa(seq)
		}
		if lowerName == "timestamp" {
			return strconv.FormatInt(time.Now().UnixMilli(), 10)
		}

		// 2. 匹配环境变量
		if val, ok := envVars[varName]; ok {
			return val
		}

		// 未匹配到则保持原样
		return match
	})
}

// mergeEnvAndRequestMetadata 合并环境公共头与单次请求头，并渲染模板占位符；单次请求同名头（大小写不敏感）覆盖环境继承项
func mergeEnvAndRequestMetadata(envVars map[string]string, requestMetadataJSON string, seq int) string {
	merged := make(map[string]string)

	for k, v := range envVars {
		trimmedKey := strings.TrimSpace(k)
		if trimmedKey == "" {
			continue
		}
		merged[trimmedKey] = renderTemplateWithSeq(v, envVars, seq)
	}

	if strings.TrimSpace(requestMetadataJSON) != "" && strings.TrimSpace(requestMetadataJSON) != "{}" {
		var reqMeta map[string]string
		if err := json.Unmarshal([]byte(requestMetadataJSON), &reqMeta); err == nil {
			for k, v := range reqMeta {
				trimmedKey := strings.TrimSpace(k)
				if trimmedKey == "" {
					continue
				}
				// 按大小写不敏感移除环境中的同名 key，防止发送重复请求头
				for existingKey := range merged {
					if strings.EqualFold(existingKey, trimmedKey) {
						delete(merged, existingKey)
					}
				}
				merged[trimmedKey] = renderTemplateWithSeq(v, envVars, seq)
			}
		}
	}

	if len(merged) == 0 {
		return "{}"
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// InvokeGRPC invokes the dynamic gRPC call, logs to history, and returns result
func (a *App) InvokeGRPC(methodID int64, envID int64, requestJSON string, metadataJSON string) (*db.CallHistory, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	m, err := db.GetMethod(a.sqlDB, methodID)
	if err != nil {
		return nil, err
	}
	proj, err := db.GetProject(a.sqlDB, m.ProjectID)
	if err != nil {
		return nil, err
	}
	env, err := db.GetEnvironment(a.sqlDB, envID)
	if err != nil {
		return nil, err
	}

	// Parse environment metadata to use as template variables
	var envVars map[string]string
	if env.MetadataJSON != "" && env.MetadataJSON != "{}" {
		_ = json.Unmarshal([]byte(env.MetadataJSON), &envVars)
	}

	// Render templates in requestJSON and metadataJSON, and merge inherited env metadata
	renderedRequestJSON := renderTemplate(requestJSON, envVars)
	renderedMetadataJSON := renderTemplate(metadataJSON, envVars)
	effectiveMetadataJSON := mergeEnvAndRequestMetadata(envVars, metadataJSON, 0)

	port := env.Port
	cfg, err := db.GetProjectEnvConfig(a.sqlDB, proj.ID, env.ID)
	if err == nil && cfg != nil && cfg.Port > 0 {
		port = cfg.Port
	}

	versionID, files, err := a.loadProjectVersionProtoFiles(proj)
	if err != nil {
		return nil, err
	}
	md, err := proto.GetMethodDescriptorFromFiles(versionID, files, m.PackageName, m.ServiceName, m.MethodName)
	if err != nil {
		return nil, fmt.Errorf("failed to get method descriptor: %w", err)
	}

	fmt.Printf("[INFO] Invoking gRPC method=%s.%s env=%q env_headers=%d\n",
		m.ServiceName, m.MethodName, env.Name, len(envVars))

	// Invoke the gRPC call
	res, err := grpc.InvokeGRPCWithDescriptor(
		md,
		env.Host,
		port,
		env.TLSEnabled,
		effectiveMetadataJSON,
		renderedRequestJSON,
		env.TimeoutSec,
	)
	if err != nil {
		return nil, err
	}

	history := &db.CallHistory{
		MethodID:      methodID,
		EnvironmentID: envID,
		RequestJSON:   renderedRequestJSON,
		MetadataJSON:  renderedMetadataJSON,
		ResponseJSON:  res.ResponseJSON,
		GRPCStatus:    res.Status,
		ErrorMessage:  res.ErrorMessage,
		ElapsedMS:     res.Elapsed.Milliseconds(),
	}

	// Insert into history
	hID, err := db.InsertCallHistory(a.sqlDB, history)
	if err != nil {
		return nil, err
	}
	history.ID = hID
	history.ProjectName = proj.Name
	history.ServiceName = m.ServiceName
	history.MethodName = m.MethodName
	history.EnvironmentName = env.Name

	return history, nil
}

// GetCallHistory queries execution history
func (a *App) GetCallHistory(projectID int64, envID int64, statusFilter string, limit int) ([]db.CallHistory, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetCallHistory(a.sqlDB, projectID, envID, statusFilter, limit)
}

// ClearCallHistory wipes all history logs
func (a *App) ClearCallHistory() error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	return db.ClearCallHistory(a.sqlDB)
}

type ExportedExample struct {
	PackageName         string `json:"package_name"`
	ServiceName         string `json:"service_name"`
	MethodName          string `json:"method_name"`
	Name                string `json:"name"`
	RequestJSON         string `json:"request_json"`
	MetadataJSON        string `json:"metadata_json"`
	ResponseExampleJSON string `json:"response_example_json"`
	BatchResultJSON     string `json:"batch_result_json,omitempty"`
}

// ExportProjectExamples exports all request examples of a project as a JSON string
func (a *App) ExportProjectExamples(projectID int64) (string, error) {
	if a.sqlDB == nil {
		return "", fmt.Errorf("database not initialized")
	}
	// Query examples with service/method names (only active methods of current version)
	rows, err := a.sqlDB.Query(`
		SELECT m.package_name, m.service_name, m.method_name, re.name, re.request_json, re.metadata_json, re.response_example_json, re.batch_result_json
		FROM request_examples re
		JOIN rpc_methods m ON re.method_id = m.id
		WHERE m.project_id = ? AND m.is_active = 1
	`, projectID)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var list []ExportedExample
	for rows.Next() {
		var ex ExportedExample
		err := rows.Scan(&ex.PackageName, &ex.ServiceName, &ex.MethodName, &ex.Name, &ex.RequestJSON, &ex.MetadataJSON, &ex.ResponseExampleJSON, &ex.BatchResultJSON)
		if err != nil {
			return "", err
		}
		list = append(list, ex)
	}

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ImportProjectExamples imports request examples from a JSON string under a project
func (a *App) ImportProjectExamples(projectID int64, jsonStr string) (int, error) {
	if a.sqlDB == nil {
		return 0, fmt.Errorf("database not initialized")
	}

	var list []ExportedExample
	if err := json.Unmarshal([]byte(jsonStr), &list); err != nil {
		return 0, fmt.Errorf("invalid JSON data: %w", err)
	}

	// Retrieve all methods for matching
	methods, err := db.GetMethods(a.sqlDB, projectID)
	if err != nil {
		return 0, err
	}

	type methodKey struct {
		pkg string
		svc string
		mth string
	}
	methodMap := make(map[methodKey]int64)
	for _, m := range methods {
		key := methodKey{pkg: m.PackageName, svc: m.ServiceName, mth: m.MethodName}
		methodMap[key] = m.ID
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	importedCount := 0
	for _, ex := range list {
		key := methodKey{pkg: ex.PackageName, svc: ex.ServiceName, mth: ex.MethodName}
		methodID, exists := methodMap[key]
		if !exists {
			// Skip mismatch
			continue
		}

		// Check if an example with this name already exists for this method
		var existingID int64
		err = tx.QueryRow("SELECT id FROM request_examples WHERE method_id = ? AND name = ?", methodID, ex.Name).Scan(&existingID)
		if err == sql.ErrNoRows {
			// Insert new example
			_, err = tx.Exec(`
				INSERT INTO request_examples (method_id, name, request_json, metadata_json, response_example_json, batch_result_json, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			`, methodID, ex.Name, ex.RequestJSON, ex.MetadataJSON, ex.ResponseExampleJSON, ex.BatchResultJSON)
			if err != nil {
				return 0, err
			}
			importedCount++
		} else if err == nil {
			// Update existing example
			_, err = tx.Exec(`
				UPDATE request_examples 
				SET request_json = ?, metadata_json = ?, response_example_json = ?, batch_result_json = ?, updated_at = CURRENT_TIMESTAMP
				WHERE id = ?
			`, ex.RequestJSON, ex.MetadataJSON, ex.ResponseExampleJSON, ex.BatchResultJSON, existingID)
			if err != nil {
				return 0, err
			}
			importedCount++
		} else {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return importedCount, nil
}

// ExportProtoProjectZip exports the proto files (or RESTful raw spec) and request examples of the current version as a ZIP file (base64 string)
func (a *App) ExportProtoProjectZip(projectID int64) (string, error) {
	if a.sqlDB == nil {
		return "", fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return "", fmt.Errorf("project not found: %w", err)
	}
	return a.ExportProjectVersionZip(projectID, proj.CurrentVersionID)
}

// ExportProjectVersionZip 从数据库直接打包导出指定版本的源码/配置与预设样例为 ZIP（base64）
func (a *App) ExportProjectVersionZip(projectID int64, versionID int64) (string, error) {
	if a.sqlDB == nil {
		return "", fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return "", fmt.Errorf("project not found: %w", err)
	}
	ver, err := db.GetProjectVersion(a.sqlDB, versionID)
	if err != nil {
		return "", fmt.Errorf("project version not found: %w", err)
	}
	if ver.ProjectID != projectID {
		return "", fmt.Errorf("version %d does not belong to project %d", versionID, projectID)
	}

	examplesJSON, err := a.ExportProjectExamples(projectID)
	if err != nil {
		return "", fmt.Errorf("failed to export examples: %w", err)
	}

	var buf bytes.Buffer
	zipWriter := zip.NewWriter(&buf)

	if proj.ProjectType == "restful" {
		entryName := strings.TrimSpace(ver.SourceName)
		if entryName == "" {
			if ver.SourceType == "soapui_xml" {
				entryName = "api_spec.xml"
			} else {
				entryName = "api_spec.json"
			}
		}
		payload := ver.RawContent
		if len(payload) == 0 {
			entryName = "methods_snapshot.json"
			payload = []byte(ver.MethodsSnapshotJSON)
		}
		zf, err := zipWriter.Create(filepath.ToSlash(entryName))
		if err != nil {
			return "", fmt.Errorf("failed to create restful entry in zip: %w", err)
		}
		if _, err := zf.Write(payload); err != nil {
			return "", fmt.Errorf("failed to write restful entry to zip: %w", err)
		}
	} else if proj.ProjectType == "soap" {
		files, err := db.GetVersionFiles(a.sqlDB, versionID)
		if err == nil && len(files) > 0 {
			for _, f := range files {
				if strings.EqualFold(filepath.Base(f.RelativePath), "_request_examples.json") {
					continue
				}
				zf, err := zipWriter.Create(filepath.ToSlash(f.RelativePath))
				if err != nil {
					return "", fmt.Errorf("failed to create soap zip entry %s: %w", f.RelativePath, err)
				}
				if _, err := io.WriteString(zf, f.Content); err != nil {
					return "", fmt.Errorf("failed to write soap zip entry %s: %w", f.RelativePath, err)
				}
			}
		} else {
			entryName := strings.TrimSpace(ver.SourceName)
			if entryName == "" {
				switch ver.SourceType {
				case "apifox_soap_json":
					entryName = "soap_apifox.json"
				case "soapui_soap_xml":
					entryName = "soapui_project.xml"
				case "wsdl_zip":
					entryName = "service.zip"
				default:
					entryName = "service.wsdl"
				}
			}
			payload := ver.RawContent
			if len(payload) == 0 {
				entryName = "methods_snapshot.json"
				payload = []byte(ver.MethodsSnapshotJSON)
			}
			zf, err := zipWriter.Create(filepath.ToSlash(entryName))
			if err != nil {
				return "", fmt.Errorf("failed to create soap entry in zip: %w", err)
			}
			if _, err := zf.Write(payload); err != nil {
				return "", fmt.Errorf("failed to write soap entry to zip: %w", err)
			}
		}
	} else {
		files, err := db.GetVersionFiles(a.sqlDB, versionID)
		if err != nil {
			return "", fmt.Errorf("failed to load version files from database: %w", err)
		}
		for _, f := range files {
			if strings.EqualFold(filepath.Base(f.RelativePath), "_request_examples.json") {
				continue
			}
			zf, err := zipWriter.Create(filepath.ToSlash(f.RelativePath))
			if err != nil {
				return "", fmt.Errorf("failed to create zip entry %s: %w", f.RelativePath, err)
			}
			if _, err := io.WriteString(zf, f.Content); err != nil {
				return "", fmt.Errorf("failed to write zip entry %s: %w", f.RelativePath, err)
			}
		}
	}

	examplesFile, err := zipWriter.Create("_request_examples.json")
	if err != nil {
		return "", fmt.Errorf("failed to create examples entry in zip: %w", err)
	}
	if _, err := examplesFile.Write([]byte(examplesJSON)); err != nil {
		return "", fmt.Errorf("failed to write examples to zip: %w", err)
	}

	if err := zipWriter.Close(); err != nil {
		return "", fmt.Errorf("failed to close zip writer: %w", err)
	}

	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// SelectDirectory 打开系统文件夹选择对话框并返回选中路径
func (a *App) SelectDirectory() (string, error) {
	const title = "选择 Proto 项目所在的文件夹"
	if a.openDirFn != nil {
		return a.openDirFn(title)
	}
	dir, err := vivaapp.OpenDirectory(vivaapp.OpenDirectoryOptions{
		Title: title,
	})
	if errors.Is(err, vivaapp.ErrCanceled) {
		return "", nil
	}
	return dir, err
}

// IsDirectory returns true if the path is a directory
func (a *App) IsDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// ImportProtoProjectFromDirectory handles reading and parsing a proto project from a local directory directly into DB
func (a *App) ImportProtoProjectFromDirectory(projectName string, srcDir string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	files, examplesJSON, err := proto.ReadProtoFilesFromDirectory(srcDir, true)
	if err != nil {
		return nil, err
	}

	_, methods, err := proto.ParseProtoFilesFromMemory(files)
	if err != nil {
		return nil, err
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, 'local_dir', '', 'grpc', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		projectName)
	if err != nil {
		return nil, err
	}
	projectID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	versionID, verStr, err := saveNewProtoVersionTx(tx, projectID, version, "local_dir", filepath.Base(srcDir), files, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Imported proto project from directory id=%d name=%q version=%q (id=%d) files=%d methods=%d\n",
		projectID, projectName, verStr, versionID, len(files), len(methods))

	if strings.TrimSpace(examplesJSON) != "" {
		_, _ = a.ImportProjectExamples(projectID, examplesJSON)
	}

	return db.GetProject(a.sqlDB, projectID)
}

// UpdateProtoProjectFromDirectory updates an existing proto project from a local directory and saves a new version in DB.
func (a *App) UpdateProtoProjectFromDirectory(projectID int64, srcDir string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	files, examplesJSON, err := proto.ReadProtoFilesFromDirectory(srcDir, true)
	if err != nil {
		return nil, fmt.Errorf("failed to read proto files from directory: %w", err)
	}

	_, methods, err := proto.ParseProtoFilesFromMemory(files)
	if err != nil {
		return nil, fmt.Errorf("failed to parse proto files from directory: %w", err)
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	versionID, verStr, err := saveNewProtoVersionTx(tx, projectID, version, "local_dir", filepath.Base(srcDir), files, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Updated proto project from directory id=%d name=%q new_version=%q (id=%d) files=%d methods=%d\n",
		projectID, proj.Name, verStr, versionID, len(files), len(methods))

	if strings.TrimSpace(examplesJSON) != "" {
		_, _ = a.ImportProjectExamples(projectID, examplesJSON)
	}

	if proj.RootPath != "" {
		cleanedPath := filepath.FromSlash(proj.RootPath)
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(cleanedPath); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	return db.GetProject(a.sqlDB, projectID)
}

// ImportProtoProjectFromFilePath reads a file from filePath, base64 encodes it, and imports it
func (a *App) ImportProtoProjectFromFilePath(projectName string, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	fileName := filepath.Base(filePath)
	return a.ImportProtoProject(projectName, fileName, b64, version)
}

// UpdateProtoProjectFromFilePath reads a file from filePath, base64 encodes it, and updates the project with it
func (a *App) UpdateProtoProjectFromFilePath(projectID int64, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	fileName := filepath.Base(filePath)
	return a.UpdateProtoProject(projectID, fileName, b64, version)
}

// ImportRestfulProject handles decoding and saving restful project metadata and snapshot to DB
func (a *App) ImportRestfulProject(projectName string, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	parsedMethods, sourceType, err := restful.ParseRestfulExport(data, fileName)
	if err != nil {
		return nil, err
	}

	methods := make([]db.RPCMethod, 0, len(parsedMethods))
	for _, m := range parsedMethods {
		methods = append(methods, db.RPCMethod{
			PackageName: m.Folder,
			ServiceName: m.Path,
			MethodName:  fmt.Sprintf("%s - %s", m.HTTPMethod, m.Summary),
			RequestType: m.RequestType,
		})
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, ?, '', 'restful', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		projectName, sourceType)
	if err != nil {
		return nil, err
	}
	projectID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	versionID, verStr, err := saveNewRestfulVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), data, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Imported restful project id=%d name=%q version=%q (id=%d) methods=%d\n",
		projectID, projectName, verStr, versionID, len(methods))

	return db.GetProject(a.sqlDB, projectID)
}

// ImportRestfulProjectFromFilePath reads a restful file from filePath and imports it
func (a *App) ImportRestfulProjectFromFilePath(projectName string, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	fileName := filepath.Base(filePath)
	return a.ImportRestfulProject(projectName, fileName, b64, version)
}

// UpdateRestfulProject updates an existing restful project by saving a new version snapshot into DB
func (a *App) UpdateRestfulProject(projectID int64, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	parsedMethods, sourceType, err := restful.ParseRestfulExport(data, fileName)
	if err != nil {
		return nil, err
	}

	methods := make([]db.RPCMethod, 0, len(parsedMethods))
	for _, m := range parsedMethods {
		methods = append(methods, db.RPCMethod{
			PackageName: m.Folder,
			ServiceName: m.Path,
			MethodName:  fmt.Sprintf("%s - %s", m.HTTPMethod, m.Summary),
			RequestType: m.RequestType,
		})
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	versionID, verStr, err := saveNewRestfulVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), data, methods)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Updated restful project id=%d name=%q new_version=%q (id=%d) methods=%d\n",
		projectID, proj.Name, verStr, versionID, len(methods))

	return db.GetProject(a.sqlDB, projectID)
}

// UpdateRestfulProjectFromFilePath updates a restful project from local filepath
func (a *App) UpdateRestfulProjectFromFilePath(projectID int64, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	fileName := filepath.Base(filePath)
	return a.UpdateRestfulProject(projectID, fileName, b64, version)
}

// InvokeRESTful executes a REST HTTP request and logs it to history
func (a *App) InvokeRESTful(methodID int64, envID int64, requestJSON string, metadataJSON string) (*db.CallHistory, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	m, err := db.GetMethod(a.sqlDB, methodID)
	if err != nil {
		return nil, err
	}
	proj, err := db.GetProject(a.sqlDB, m.ProjectID)
	if err != nil {
		return nil, err
	}
	env, err := db.GetEnvironment(a.sqlDB, envID)
	if err != nil {
		return nil, err
	}

	// Parse environment metadata for templates
	var envVars map[string]string
	if env.MetadataJSON != "" && env.MetadataJSON != "{}" {
		_ = json.Unmarshal([]byte(env.MetadataJSON), &envVars)
	}

	port := env.Port
	basePath := ""
	cfg, err := db.GetProjectEnvConfig(a.sqlDB, proj.ID, env.ID)
	if err == nil && cfg != nil {
		if cfg.Port > 0 {
			port = cfg.Port
		}
		basePath = cfg.BasePath
	}

	// Render templates and merge inherited env headers
	renderedRequestJSON := renderTemplate(requestJSON, envVars)
	renderedMetadataJSON := renderTemplate(metadataJSON, envVars)
	effectiveMetadataJSON := mergeEnvAndRequestMetadata(envVars, metadataJSON, 0)
	renderedPath := renderTemplate(m.ServiceName, envVars)

	if basePath != "" {
		renderedBasePath := renderTemplate(basePath, envVars)
		renderedPath = renderedBasePath + "/" + strings.TrimPrefix(renderedPath, "/")
		renderedPath = strings.ReplaceAll(renderedPath, "//", "/")
		if !strings.HasPrefix(renderedPath, "/") {
			renderedPath = "/" + renderedPath
		}
	}

	// Extract HTTP method from method_name
	parts := strings.SplitN(m.MethodName, " - ", 2)
	httpMethod := "GET"
	if len(parts) > 0 {
		httpMethod = strings.ToUpper(parts[0])
	}

	fmt.Printf("[INFO] Invoking RESTful method=%s path=%s env=%q env_headers=%d\n",
		httpMethod, renderedPath, env.Name, len(envVars))

	// Invoke the REST call
	res, err := restful.InvokeRESTful(
		httpMethod,
		renderedPath,
		env.Host,
		port,
		env.TLSEnabled,
		effectiveMetadataJSON,
		renderedRequestJSON,
		m.RequestType,
		env.TimeoutSec,
	)
	if err != nil {
		return nil, err
	}

	history := &db.CallHistory{
		MethodID:      methodID,
		EnvironmentID: envID,
		RequestJSON:   renderedRequestJSON,
		MetadataJSON:  renderedMetadataJSON,
		ResponseJSON:  res.ResponseJSON,
		GRPCStatus:    res.Status,
		ErrorMessage:  res.ErrorMessage,
		ElapsedMS:     res.Elapsed.Milliseconds(),
	}

	hID, err := db.InsertCallHistory(a.sqlDB, history)
	if err != nil {
		return nil, err
	}

	history.ID = hID
	history.ProjectName = proj.Name
	history.ServiceName = m.ServiceName
	history.MethodName = m.MethodName
	history.EnvironmentName = env.Name

	return history, nil
}

// ImportSOAPProject 解析并导入 SOAP 项目（支持 WSDL、含外部 XSD 的 ZIP、Apifox JSON、SoapUI XML）
func (a *App) ImportSOAPProject(projectName string, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	ops, sourceType, files, err := soap.ParseSOAPExport(data, fileName)
	if err != nil {
		return nil, err
	}
	methods, examplesByMethod := convertSOAPOpsToRPCMethods(ops)

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, ?, '', 'soap', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		projectName, sourceType)
	if err != nil {
		return nil, err
	}
	projectID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	versionID, verStr, exampleCount, err := saveNewSOAPVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), data, files, methods, examplesByMethod)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Imported soap project id=%d name=%q source=%s version=%q (id=%d) methods=%d examples=%d\n",
		projectID, projectName, sourceType, verStr, versionID, len(methods), exampleCount)

	return db.GetProject(a.sqlDB, projectID)
}

// ImportSOAPProjectFromFilePath 从本地文件路径读取并导入 SOAP 项目
func (a *App) ImportSOAPProjectFromFilePath(projectName string, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	return a.ImportSOAPProject(projectName, filepath.Base(filePath), b64, version)
}

// UpdateSOAPProject 更新已有 SOAP 项目并保存新的历史版本快照
func (a *App) UpdateSOAPProject(projectID int64, fileName string, fileDataB64 string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}

	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	ops, sourceType, files, err := soap.ParseSOAPExport(data, fileName)
	if err != nil {
		return nil, err
	}
	methods, examplesByMethod := convertSOAPOpsToRPCMethods(ops)

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	versionID, verStr, exampleCount, err := saveNewSOAPVersionTx(tx, projectID, version, sourceType, filepath.Base(fileName), data, files, methods, examplesByMethod)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Updated soap project id=%d name=%q source=%s new_version=%q (id=%d) methods=%d examples=%d\n",
		projectID, proj.Name, sourceType, verStr, versionID, len(methods), exampleCount)

	return db.GetProject(a.sqlDB, projectID)
}

// UpdateSOAPProjectFromFilePath 从本地文件路径更新已有 SOAP 项目
func (a *App) UpdateSOAPProjectFromFilePath(projectID int64, filePath string, version string) (*db.ProtoProject, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	return a.UpdateSOAPProject(projectID, filepath.Base(filePath), b64, version)
}

// InvokeSOAP 执行单次 SOAP HTTP 调用并写入调用历史
func (a *App) InvokeSOAP(methodID int64, envID int64, requestXML string, metadataJSON string, soapVersionOverride string, soapActionOverride string) (*db.CallHistory, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	m, err := db.GetMethod(a.sqlDB, methodID)
	if err != nil {
		return nil, err
	}
	proj, err := db.GetProject(a.sqlDB, m.ProjectID)
	if err != nil {
		return nil, err
	}
	env, err := db.GetEnvironment(a.sqlDB, envID)
	if err != nil {
		return nil, err
	}

	var envVars map[string]string
	if env.MetadataJSON != "" && env.MetadataJSON != "{}" {
		_ = json.Unmarshal([]byte(env.MetadataJSON), &envVars)
	}

	port := env.Port
	basePath := ""
	cfg, err := db.GetProjectEnvConfig(a.sqlDB, proj.ID, env.ID)
	if err == nil && cfg != nil {
		if cfg.Port > 0 {
			port = cfg.Port
		}
		basePath = cfg.BasePath
	}

	renderedRequestXML := renderTemplate(requestXML, envVars)
	renderedMetadataJSON := renderTemplate(metadataJSON, envVars)
	effectiveMetadataJSON := mergeEnvAndRequestMetadata(envVars, metadataJSON, 0)
	renderedPath := renderTemplate(m.ServiceName, envVars)

	if basePath != "" {
		renderedBasePath := renderTemplate(basePath, envVars)
		renderedPath = renderedBasePath + "/" + strings.TrimPrefix(renderedPath, "/")
		renderedPath = strings.ReplaceAll(renderedPath, "//", "/")
		if !strings.HasPrefix(renderedPath, "/") {
			renderedPath = "/" + renderedPath
		}
	}

	meta := soap.UnmarshalMethodMeta(m.ResponseType)
	effectiveVersion := m.RequestType
	if strings.TrimSpace(soapVersionOverride) != "" {
		effectiveVersion = soapVersionOverride
	}
	effectiveVersion = soap.NormalizeSOAPVersion(effectiveVersion)

	effectiveAction := meta.SOAPAction
	if strings.TrimSpace(soapActionOverride) != "" {
		effectiveAction = soapActionOverride
	}
	effectiveAction = renderTemplate(effectiveAction, envVars)

	fmt.Printf("[INFO] Invoking SOAP method=%s version=%s action=%q path=%s env=%q\n",
		m.MethodName, effectiveVersion, effectiveAction, renderedPath, env.Name)

	res, err := soap.InvokeSOAP(
		renderedPath,
		env.Host,
		port,
		env.TLSEnabled,
		effectiveVersion,
		effectiveAction,
		effectiveMetadataJSON,
		renderedRequestXML,
		env.TimeoutSec,
	)
	if err != nil {
		return nil, err
	}

	history := &db.CallHistory{
		MethodID:      methodID,
		EnvironmentID: envID,
		RequestJSON:   renderedRequestXML,
		MetadataJSON:  renderedMetadataJSON,
		ResponseJSON:  res.ResponseXML,
		GRPCStatus:    res.Status,
		ErrorMessage:  res.ErrorMessage,
		ElapsedMS:     res.Elapsed.Milliseconds(),
	}

	hID, err := db.InsertCallHistory(a.sqlDB, history)
	if err != nil {
		return nil, err
	}

	history.ID = hID
	history.ProjectName = proj.Name
	history.ServiceName = m.ServiceName
	history.MethodName = m.MethodName
	history.EnvironmentName = env.Name

	return history, nil
}

// GetProjectEnvConfigs retrieves all overrides for the environment
func (a *App) GetProjectEnvConfigs(envID int64) ([]db.ProjectEnvConfig, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetProjectEnvConfigs(a.sqlDB, envID)
}

// SaveProjectEnvConfig saves or updates a project environment config override
func (a *App) SaveProjectEnvConfig(projectID int64, envID int64, port int, basePath string) error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	cfg := &db.ProjectEnvConfig{
		ProjectID:     projectID,
		EnvironmentID: envID,
		Port:          port,
		BasePath:      basePath,
	}
	return db.SaveProjectEnvConfig(a.sqlDB, cfg)
}

// SelectFile 打开系统文件选择对话框并返回选中文件路径
func (a *App) SelectFile() (string, error) {
	const title = "选择要上传的文件"
	if a.openFileFn != nil {
		return a.openFileFn(title)
	}
	files, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{
		Title:         title,
		AllowMultiple: false,
	})
	if errors.Is(err, vivaapp.ErrCanceled) || len(files) == 0 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return files[0], nil
}

// SaveFile 打开系统保存对话框并将 Base64 编码的二进制数据写入本地磁盘
func (a *App) SaveFile(defaultFilename string, fileDataB64 string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(fileDataB64)
	if err != nil {
		return "", fmt.Errorf("failed to decode file content: %w", err)
	}
	var savePath string
	if a.saveFileFn != nil {
		savePath, err = a.saveFileFn("保存下载文件", defaultFilename)
	} else {
		savePath, err = vivaapp.SaveFile(vivaapp.SaveFileOptions{
			Title:         "保存下载文件",
			SuggestedName: defaultFilename,
		})
	}
	if errors.Is(err, vivaapp.ErrCanceled) {
		return "", nil
	}
	if err != nil || savePath == "" {
		return "", err
	}
	if err := os.WriteFile(savePath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return savePath, nil
}

// ImportProjectFromURL downloads project file from url and imports it
func (a *App) ImportProjectFromURL(projectName string, importURL string, projectType string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	// SOAP 在线 URL 支持 ?wsdl 自动递归拉取外部 XSD / WSDL，也兼容 URL 指向 ZIP / Apifox / SoapUI
	if projectType == "soap" {
		ops, sourceType, files, rawData, inferredName, err := soap.ParseSOAPFromURL(importURL)
		if err != nil {
			return nil, err
		}
		methods, examplesByMethod := convertSOAPOpsToRPCMethods(ops)

		tx, err := a.sqlDB.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()

		res, err := tx.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, ?, '', 'soap', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
			projectName, sourceType)
		if err != nil {
			return nil, err
		}
		projectID, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}

		versionID, verStr, exampleCount, err := saveNewSOAPVersionTx(tx, projectID, version, sourceType, inferredName, rawData, files, methods, examplesByMethod)
		if err != nil {
			return nil, err
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		fmt.Printf("[INFO] Imported soap project from URL id=%d name=%q source=%s version=%q (id=%d) files=%d methods=%d examples=%d\n",
			projectID, projectName, sourceType, verStr, versionID, len(files), len(methods), exampleCount)

		return db.GetProject(a.sqlDB, projectID)
	}

	// Fetch file from URL with a timeout
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", importURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create download request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download from URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download from URL, server returned status: %s", resp.Status)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read download content: %w", err)
	}

	fileName := filepath.Base(importURL)
	// If the file name doesn't have an extension, try to infer it from Content-Type
	if !strings.Contains(fileName, ".") {
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "json") {
			fileName += ".json"
		} else if strings.Contains(ct, "xml") {
			fileName += ".xml"
		} else if strings.Contains(ct, "zip") {
			fileName += ".zip"
		} else {
			fileName += ".proto" // fallback
		}
	}

	b64 := base64.StdEncoding.EncodeToString(data)

	if projectType == "restful" {
		return a.ImportRestfulProject(projectName, fileName, b64, version)
	}
	return a.ImportProtoProject(projectName, fileName, b64, version)
}

// UpdateProjectFromURL downloads updated project file from url and updates the project
func (a *App) UpdateProjectFromURL(projectID int64, updateURL string, projectType string, version string) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	if projectType == "soap" {
		proj, err := db.GetProject(a.sqlDB, projectID)
		if err != nil {
			return nil, fmt.Errorf("project not found: %w", err)
		}
		ops, sourceType, files, rawData, inferredName, err := soap.ParseSOAPFromURL(updateURL)
		if err != nil {
			return nil, err
		}
		methods, examplesByMethod := convertSOAPOpsToRPCMethods(ops)

		tx, err := a.sqlDB.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()

		versionID, verStr, exampleCount, err := saveNewSOAPVersionTx(tx, projectID, version, sourceType, inferredName, rawData, files, methods, examplesByMethod)
		if err != nil {
			return nil, err
		}

		if err := tx.Commit(); err != nil {
			return nil, err
		}

		fmt.Printf("[INFO] Updated soap project from URL id=%d name=%q source=%s new_version=%q (id=%d) files=%d methods=%d examples=%d\n",
			projectID, proj.Name, sourceType, verStr, versionID, len(files), len(methods), exampleCount)

		return db.GetProject(a.sqlDB, projectID)
	}

	// Fetch file from URL with a timeout
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", updateURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create download request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download from URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download from URL, server returned status: %s", resp.Status)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read download content: %w", err)
	}

	fileName := filepath.Base(updateURL)
	// If the file name doesn't have an extension, try to infer it from Content-Type
	if !strings.Contains(fileName, ".") {
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "json") {
			fileName += ".json"
		} else if strings.Contains(ct, "xml") {
			fileName += ".xml"
		} else if strings.Contains(ct, "zip") {
			fileName += ".zip"
		} else {
			fileName += ".proto" // fallback
		}
	}

	b64 := base64.StdEncoding.EncodeToString(data)

	if projectType == "restful" {
		return a.UpdateRestfulProject(projectID, fileName, b64, version)
	}
	return a.UpdateProtoProject(projectID, fileName, b64, version)
}

// GetProjectVersions 查询指定项目的所有历史版本列表
func (a *App) GetProjectVersions(projectID int64) ([]db.ProjectVersion, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return db.GetProjectVersions(a.sqlDB, projectID)
}

// SwitchProjectVersion 切换项目当前激活版本并同步方法列表，保留关联样例与调用历史
func (a *App) SwitchProjectVersion(projectID int64, versionID int64) (*db.ProtoProject, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	proj, err := db.GetProject(a.sqlDB, projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	ver, err := db.GetProjectVersion(a.sqlDB, versionID)
	if err != nil {
		return nil, fmt.Errorf("project version not found: %w", err)
	}
	if ver.ProjectID != projectID {
		return nil, fmt.Errorf("version %d does not belong to project %d", versionID, projectID)
	}
	if proj.CurrentVersionID == versionID {
		return proj, nil
	}

	var methods []db.RPCMethod
	if strings.TrimSpace(ver.MethodsSnapshotJSON) != "" {
		if err := json.Unmarshal([]byte(ver.MethodsSnapshotJSON), &methods); err != nil {
			return nil, fmt.Errorf("failed to parse version methods snapshot: %w", err)
		}
	}
	// 兜底：若 gRPC 版本快照为空，尝试从数据库源码重新解析
	if len(methods) == 0 && (proj.ProjectType == "grpc" || proj.ProjectType == "") {
		dbFiles, err := db.GetVersionFiles(a.sqlDB, versionID)
		if err == nil && len(dbFiles) > 0 {
			srcFiles := make([]proto.ProtoSourceFile, 0, len(dbFiles))
			for _, f := range dbFiles {
				srcFiles = append(srcFiles, proto.ProtoSourceFile{
					RelativePath: f.RelativePath,
					Content:      f.Content,
					ContentHash:  f.ContentHash,
					HasService:   f.HasService,
				})
			}
			_, parsed, parseErr := proto.ParseProtoFilesFromMemory(srcFiles)
			if parseErr == nil {
				methods = parsed
			}
		}
	}

	tx, err := a.sqlDB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := db.SyncProjectMethodsTx(tx, projectID, methods); err != nil {
		return nil, fmt.Errorf("failed to sync methods for version switch: %w", err)
	}
	if _, err := tx.Exec("UPDATE proto_projects SET current_version_id = ?, source_type = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		versionID, ver.SourceType, projectID); err != nil {
		return nil, fmt.Errorf("failed to update current version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	fmt.Printf("[INFO] Switched project id=%d name=%q to version=%q (id=%d) methods=%d\n",
		projectID, proj.Name, ver.Version, versionID, len(methods))

	return db.GetProject(a.sqlDB, projectID)
}

// RenameProjectVersion 修改指定版本的版本号（支持自定义修改）
func (a *App) RenameProjectVersion(projectID int64, versionID int64, newVersion string) (*db.ProjectVersion, error) {
	if a.sqlDB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	ver, err := db.RenameProjectVersion(a.sqlDB, projectID, versionID, newVersion)
	if err != nil {
		return nil, err
	}
	fmt.Printf("[INFO] Renamed project version id=%d project_id=%d to version=%q\n", versionID, projectID, ver.Version)
	return ver, nil
}

// DeleteProjectVersion 删除指定非当前历史版本
func (a *App) DeleteProjectVersion(projectID int64, versionID int64) error {
	if a.sqlDB == nil {
		return fmt.Errorf("database not initialized")
	}
	if err := db.DeleteProjectVersion(a.sqlDB, projectID, versionID); err != nil {
		return err
	}
	proto.InvalidateVersionCache(versionID)
	fmt.Printf("[INFO] Deleted project version id=%d project_id=%d\n", versionID, projectID)
	return nil
}

// migrateLegacyProjectsToDB 在启动时自动将历史磁盘 Proto 项目与旧版 RESTful 项目迁移至数据库版本体系
func (a *App) migrateLegacyProjectsToDB() {
	if a.sqlDB == nil {
		return
	}

	rows, err := a.sqlDB.Query(`SELECT id, name, source_type, root_path, project_type, updated_at 
		FROM proto_projects WHERE current_version_id = 0`)
	if err != nil {
		fmt.Printf("[WARN] Failed to query legacy projects for migration: %v\n", err)
		return
	}

	type legacyProj struct {
		id          int64
		name        string
		sourceType  string
		rootPath    string
		projectType string
		updatedAt   string
	}
	var legacies []legacyProj
	for rows.Next() {
		var lp legacyProj
		if scanErr := rows.Scan(&lp.id, &lp.name, &lp.sourceType, &lp.rootPath, &lp.projectType, &lp.updatedAt); scanErr == nil {
			legacies = append(legacies, lp)
		}
	}
	rows.Close()

	if len(legacies) == 0 {
		return
	}

	for _, lp := range legacies {
		methods, err := db.GetAllProjectMethods(a.sqlDB, lp.id)
		if err != nil {
			fmt.Printf("[WARN] Failed to load methods for legacy project id=%d name=%q: %v\n", lp.id, lp.name, err)
			continue
		}
		snapshotBytes, err := json.Marshal(methods)
		if err != nil {
			fmt.Printf("[WARN] Failed to marshal methods for legacy project id=%d: %v\n", lp.id, err)
			continue
		}

		// 优先沿用原 updated_at 的毫秒时间戳作为初始版本号
		defaultVer := strconv.FormatInt(time.Now().UnixMilli(), 10)
		if parsedTime, parseErr := time.Parse("2006-01-02 15:04:05", lp.updatedAt); parseErr == nil && parsedTime.UnixMilli() > 0 {
			defaultVer = strconv.FormatInt(parsedTime.UnixMilli(), 10)
		}

		var protoFiles []proto.ProtoSourceFile
		var cleanedDiskPath string
		if lp.projectType == "grpc" || lp.projectType == "" {
			if lp.rootPath == "" {
				fmt.Printf("[WARN] Legacy gRPC project id=%d name=%q has empty root_path, skipping migration\n", lp.id, lp.name)
				continue
			}
			cleanedDiskPath = filepath.FromSlash(lp.rootPath)
			if _, statErr := os.Stat(cleanedDiskPath); os.IsNotExist(statErr) {
				fmt.Printf("[WARN] Legacy gRPC project directory missing for id=%d path=%s, skipping migration\n", lp.id, cleanedDiskPath)
				continue
			}
			loadedFiles, _, readErr := proto.ReadProtoFilesFromDirectory(cleanedDiskPath, false)
			if readErr != nil {
				fmt.Printf("[WARN] Failed to read legacy proto files for id=%d path=%s: %v\n", lp.id, cleanedDiskPath, readErr)
				continue
			}
			protoFiles = loadedFiles
		}

		tx, err := a.sqlDB.Begin()
		if err != nil {
			fmt.Printf("[WARN] Failed to begin migration transaction for project id=%d: %v\n", lp.id, err)
			continue
		}

		verStr, err := db.ResolveVersionNameTx(tx, lp.id, defaultVer)
		if err != nil {
			verStr, err = db.ResolveVersionNameTx(tx, lp.id, "")
		}
		if err != nil {
			tx.Rollback()
			fmt.Printf("[WARN] Failed to resolve migration version name for project id=%d: %v\n", lp.id, err)
			continue
		}

		fileCount := len(protoFiles)
		if lp.projectType == "restful" {
			fileCount = 1
		}
		versionID, err := db.InsertProjectVersionTx(tx, &db.ProjectVersion{
			ProjectID:           lp.id,
			Version:             verStr,
			SourceType:          lp.sourceType,
			SourceName:          lp.name,
			MethodsSnapshotJSON: string(snapshotBytes),
			FileCount:           fileCount,
			MethodCount:         len(methods),
		})
		if err != nil {
			tx.Rollback()
			fmt.Printf("[WARN] Failed to insert migrated version for project id=%d: %v\n", lp.id, err)
			continue
		}

		if len(protoFiles) > 0 {
			dbFiles := make([]db.ProjectVersionFile, 0, len(protoFiles))
			for _, f := range protoFiles {
				dbFiles = append(dbFiles, db.ProjectVersionFile{
					ProjectID:    lp.id,
					VersionID:    versionID,
					RelativePath: f.RelativePath,
					Content:      f.Content,
					ContentHash:  f.ContentHash,
					HasService:   f.HasService,
				})
			}
			if err := db.InsertVersionFilesTx(tx, dbFiles); err != nil {
				tx.Rollback()
				fmt.Printf("[WARN] Failed to insert migrated proto files for project id=%d: %v\n", lp.id, err)
				continue
			}
		}

		if _, err := tx.Exec("UPDATE proto_projects SET current_version_id = ?, root_path = '' WHERE id = ?", versionID, lp.id); err != nil {
			tx.Rollback()
			fmt.Printf("[WARN] Failed to update migrated project id=%d: %v\n", lp.id, err)
			continue
		}

		if err := tx.Commit(); err != nil {
			fmt.Printf("[WARN] Failed to commit migration for project id=%d: %v\n", lp.id, err)
			continue
		}

		// 事务提交成功后清理旧磁盘目录
		if cleanedDiskPath != "" {
			for i := 0; i < 10; i++ {
				if rmErr := os.RemoveAll(cleanedDiskPath); rmErr == nil || os.IsNotExist(rmErr) {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
		}

		fmt.Printf("[INFO] Migrated legacy project id=%d name=%q type=%s to DB version=%q (id=%d) files=%d\n",
			lp.id, lp.name, lp.projectType, verStr, versionID, len(protoFiles))
	}
}
