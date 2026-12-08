package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type ProtoProject struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	SourceType       string    `json:"source_type"` // "single", "zip", "tar", "tar.gz", "local_dir", "apifox_json", "soapui_xml", "openapi_json"
	RootPath         string    `json:"root_path"`
	ProjectType      string    `json:"project_type"` // "grpc", "restful"
	CurrentVersionID int64     `json:"current_version_id"`
	CurrentVersion   string    `json:"current_version"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// ProjectVersion 表示项目的一个版本快照
type ProjectVersion struct {
	ID                  int64     `json:"id"`
	ProjectID           int64     `json:"project_id"`
	Version             string    `json:"version"`
	SourceType          string    `json:"source_type"`
	SourceName          string    `json:"source_name"`
	RawContent          []byte    `json:"-"`
	MethodsSnapshotJSON string    `json:"-"`
	FileCount           int       `json:"file_count"`
	MethodCount         int       `json:"method_count"`
	IsCurrent           bool      `json:"is_current"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// ProjectVersionFile 表示某个版本中保存的单个 .proto 源码文件
type ProjectVersionFile struct {
	ID           int64     `json:"id"`
	ProjectID    int64     `json:"project_id"`
	VersionID    int64     `json:"version_id"`
	RelativePath string    `json:"relative_path"`
	Content      string    `json:"content"`
	ContentHash  string    `json:"content_hash"`
	HasService   bool      `json:"has_service"`
	CreatedAt    time.Time `json:"created_at"`
}

type ProtoFile struct {
	ID           int64     `json:"id"`
	ProjectID    int64     `json:"project_id"`
	RelativePath string    `json:"relative_path"`
	ContentHash  string    `json:"content_hash"`
	CreatedAt    time.Time `json:"created_at"`
}

type RPCMethod struct {
	ID              int64  `json:"id"`
	ProjectID       int64  `json:"project_id"`
	PackageName     string `json:"package_name"`
	ServiceName     string `json:"service_name"`
	MethodName      string `json:"method_name"`
	RequestType     string `json:"request_type"`
	ResponseType    string `json:"response_type"`
	ClientStreaming bool   `json:"client_streaming"`
	ServerStreaming bool   `json:"server_streaming"`
}

type Environment struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Host         string    `json:"host"`
	Port         int       `json:"port"`
	TLSEnabled   bool      `json:"tls_enabled"`
	MetadataJSON string    `json:"metadata_json"` // JSON representation of map[string]string
	TimeoutSec   int       `json:"timeout_sec"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type RequestExample struct {
	ID                  int64     `json:"id"`
	MethodID            int64     `json:"method_id"`
	Name                string    `json:"name"`
	RequestJSON         string    `json:"request_json"`
	MetadataJSON        string    `json:"metadata_json"`
	ResponseExampleJSON string    `json:"response_example_json"`
	BatchResultJSON     string    `json:"batch_result_json"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type CallHistory struct {
	ID              int64     `json:"id"`
	MethodID        int64     `json:"method_id"`
	EnvironmentID   int64     `json:"environment_id"`
	RequestJSON     string    `json:"request_json"`
	MetadataJSON    string    `json:"metadata_json"`
	ResponseJSON    string    `json:"response_json"`
	GRPCStatus      string    `json:"grpc_status"`
	ErrorMessage    string    `json:"error_message"`
	ElapsedMS       int64     `json:"elapsed_ms"`
	IsBatch         bool      `json:"is_batch"`
	BatchSummary    string    `json:"batch_summary"`
	CreatedAt       time.Time `json:"created_at"`
	// Additional info for UI queries
	ProjectName     string    `json:"project_name,omitempty"`
	ServiceName     string    `json:"service_name,omitempty"`
	MethodName      string    `json:"method_name,omitempty"`
	EnvironmentName string    `json:"environment_name,omitempty"`
}

func GetDBPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	appDir := filepath.Join(configDir, "grpc-workbench")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		return "", err
	}
	return filepath.Join(appDir, "grpc-workbench.db"), nil
}

func GetProjectsDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	projectsDir := filepath.Join(configDir, "grpc-workbench", "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		return "", err
	}
	return projectsDir, nil
}

func InitDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	// Enable WAL mode for concurrency and FK constraints
	_, err = db.Exec("PRAGMA journal_mode=WAL;")
	if err != nil {
		db.Close()
		return nil, err
	}
	_, err = db.Exec("PRAGMA foreign_keys = ON;")
	if err != nil {
		db.Close()
		return nil, err
	}
	// 设置 SQLite 忙等待超时，避免高并发或批量写入时出现 SQLITE_BUSY
	_, err = db.Exec("PRAGMA busy_timeout = 5000;")
	if err != nil {
		db.Close()
		return nil, err
	}

	if err := createTables(db); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

func createTables(db *sql.DB) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS proto_projects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			source_type TEXT NOT NULL,
			root_path TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS proto_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES proto_projects(id) ON DELETE CASCADE,
			relative_path TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS rpc_methods (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES proto_projects(id) ON DELETE CASCADE,
			package_name TEXT NOT NULL,
			service_name TEXT NOT NULL,
			method_name TEXT NOT NULL,
			request_type TEXT NOT NULL,
			response_type TEXT NOT NULL,
			client_streaming INTEGER NOT NULL DEFAULT 0,
			server_streaming INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS environments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			host TEXT NOT NULL,
			port INTEGER NOT NULL,
			tls_enabled INTEGER NOT NULL DEFAULT 0,
			metadata_json TEXT NOT NULL DEFAULT '{}',
			timeout_sec INTEGER NOT NULL DEFAULT 30,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS request_examples (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			method_id INTEGER NOT NULL REFERENCES rpc_methods(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			request_json TEXT NOT NULL,
			metadata_json TEXT NOT NULL DEFAULT '{}',
			response_example_json TEXT NOT NULL DEFAULT '',
			batch_result_json TEXT NOT NULL DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS call_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			method_id INTEGER NOT NULL REFERENCES rpc_methods(id) ON DELETE CASCADE,
			environment_id INTEGER REFERENCES environments(id) ON DELETE SET NULL,
			request_json TEXT NOT NULL,
			metadata_json TEXT NOT NULL DEFAULT '{}',
			response_json TEXT NOT NULL,
			grpc_status TEXT NOT NULL,
			error_message TEXT NOT NULL,
			elapsed_ms INTEGER NOT NULL,
			is_batch INTEGER NOT NULL DEFAULT 0,
			batch_summary TEXT NOT NULL DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS project_env_configs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES proto_projects(id) ON DELETE CASCADE,
			environment_id INTEGER NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
			port INTEGER,
			base_path TEXT NOT NULL DEFAULT '',
			UNIQUE(project_id, environment_id)
		);`,
		`CREATE TABLE IF NOT EXISTS project_versions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES proto_projects(id) ON DELETE CASCADE,
			version TEXT NOT NULL,
			source_type TEXT NOT NULL DEFAULT '',
			source_name TEXT NOT NULL DEFAULT '',
			raw_content BLOB,
			methods_snapshot_json TEXT NOT NULL DEFAULT '[]',
			file_count INTEGER NOT NULL DEFAULT 0,
			method_count INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(project_id, version)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_project_versions_project_id ON project_versions(project_id);`,
		`CREATE TABLE IF NOT EXISTS project_version_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL REFERENCES proto_projects(id) ON DELETE CASCADE,
			version_id INTEGER NOT NULL REFERENCES project_versions(id) ON DELETE CASCADE,
			relative_path TEXT NOT NULL,
			content TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			has_service INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(version_id, relative_path)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_project_version_files_version_id ON project_version_files(version_id);`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("failed to execute query %q: %w", q, err)
		}
	}

	// Migrate environments schema for older database files
	_, _ = db.Exec("ALTER TABLE environments ADD COLUMN timeout_sec INTEGER NOT NULL DEFAULT 30;")
	// Migrate proto_projects schema for restful support
	_, _ = db.Exec("ALTER TABLE proto_projects ADD COLUMN project_type TEXT NOT NULL DEFAULT 'grpc';")
	// 增量迁移：记录当前激活的版本 ID 与方法软激活标记
	_, _ = db.Exec("ALTER TABLE proto_projects ADD COLUMN current_version_id INTEGER NOT NULL DEFAULT 0;")
	_, _ = db.Exec("ALTER TABLE rpc_methods ADD COLUMN is_active INTEGER NOT NULL DEFAULT 1;")
	// 增量迁移：支持预设样例保存批量结果、调用历史合并为单条批量记录
	_, _ = db.Exec("ALTER TABLE request_examples ADD COLUMN batch_result_json TEXT NOT NULL DEFAULT '';")
	_, _ = db.Exec("ALTER TABLE call_history ADD COLUMN is_batch INTEGER NOT NULL DEFAULT 0;")
	_, _ = db.Exec("ALTER TABLE call_history ADD COLUMN batch_summary TEXT NOT NULL DEFAULT '';")

	// Insert a default environment if none exists
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM environments").Scan(&count)
	if err == nil && count == 0 {
		_, _ = db.Exec(`INSERT INTO environments (name, host, port, tls_enabled, metadata_json) 
			VALUES ('Local Dev', 'localhost', 50051, 0, '{}')`)
	}

	return nil
}

// CRUD for Projects
func GetProjects(db *sql.DB) ([]ProtoProject, error) {
	rows, err := db.Query(`SELECT p.id, p.name, p.source_type, p.root_path, p.project_type, p.current_version_id, IFNULL(v.version, ''), p.created_at, p.updated_at 
		FROM proto_projects p 
		LEFT JOIN project_versions v ON p.current_version_id = v.id 
		ORDER BY p.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var projects []ProtoProject
	for rows.Next() {
		var p ProtoProject
		var created, updated string
		if err := rows.Scan(&p.ID, &p.Name, &p.SourceType, &p.RootPath, &p.ProjectType, &p.CurrentVersionID, &p.CurrentVersion, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		p.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
		projects = append(projects, p)
	}
	return projects, nil
}

func GetProject(db *sql.DB, id int64) (*ProtoProject, error) {
	row := db.QueryRow(`SELECT p.id, p.name, p.source_type, p.root_path, p.project_type, p.current_version_id, IFNULL(v.version, ''), p.created_at, p.updated_at 
		FROM proto_projects p 
		LEFT JOIN project_versions v ON p.current_version_id = v.id 
		WHERE p.id = ?`, id)
	var p ProtoProject
	var created, updated string
	if err := row.Scan(&p.ID, &p.Name, &p.SourceType, &p.RootPath, &p.ProjectType, &p.CurrentVersionID, &p.CurrentVersion, &created, &updated); err != nil {
		return nil, err
	}
	p.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
	p.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
	return &p, nil
}

func InsertProject(db *sql.DB, p *ProtoProject) (int64, error) {
	res, err := db.Exec("INSERT INTO proto_projects (name, source_type, root_path, project_type, created_at, updated_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		p.Name, p.SourceType, p.RootPath, p.ProjectType)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func DeleteProject(db *sql.DB, id int64) error {
	_, err := db.Exec("DELETE FROM proto_projects WHERE id = ?", id)
	return err
}

// CRUD for Files
func InsertFile(db *sql.DB, f *ProtoFile) (int64, error) {
	res, err := db.Exec("INSERT INTO proto_files (project_id, relative_path, content_hash) VALUES (?, ?, ?)",
		f.ProjectID, f.RelativePath, f.ContentHash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CRUD for Methods
func InsertMethod(db *sql.DB, m *RPCMethod) (int64, error) {
	res, err := db.Exec(`INSERT INTO rpc_methods 
		(project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming) 
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ProjectID, m.PackageName, m.ServiceName, m.MethodName, m.RequestType, m.ResponseType, m.ClientStreaming, m.ServerStreaming)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func GetMethods(db *sql.DB, projectID int64) ([]RPCMethod, error) {
	rows, err := db.Query(`SELECT id, project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming 
		FROM rpc_methods WHERE project_id = ? AND is_active = 1 ORDER BY package_name, service_name, method_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var methods []RPCMethod
	for rows.Next() {
		var m RPCMethod
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.PackageName, &m.ServiceName, &m.MethodName, &m.RequestType, &m.ResponseType, &m.ClientStreaming, &m.ServerStreaming); err != nil {
			return nil, err
		}
		methods = append(methods, m)
	}
	return methods, nil
}

// GetAllProjectMethods 查询项目下所有方法（包含未激活的历史方法），用于旧版本数据迁移
func GetAllProjectMethods(db *sql.DB, projectID int64) ([]RPCMethod, error) {
	rows, err := db.Query(`SELECT id, project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming 
		FROM rpc_methods WHERE project_id = ? ORDER BY package_name, service_name, method_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var methods []RPCMethod
	for rows.Next() {
		var m RPCMethod
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.PackageName, &m.ServiceName, &m.MethodName, &m.RequestType, &m.ResponseType, &m.ClientStreaming, &m.ServerStreaming); err != nil {
			return nil, err
		}
		methods = append(methods, m)
	}
	return methods, nil
}

func GetMethod(db *sql.DB, id int64) (*RPCMethod, error) {
	row := db.QueryRow(`SELECT id, project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming 
		FROM rpc_methods WHERE id = ?`, id)
	var m RPCMethod
	if err := row.Scan(&m.ID, &m.ProjectID, &m.PackageName, &m.ServiceName, &m.MethodName, &m.RequestType, &m.ResponseType, &m.ClientStreaming, &m.ServerStreaming); err != nil {
		return nil, err
	}
	return &m, nil
}

// CRUD for Environments
func GetEnvironments(db *sql.DB) ([]Environment, error) {
	rows, err := db.Query("SELECT id, name, host, port, tls_enabled, metadata_json, timeout_sec, created_at, updated_at FROM environments ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var envs []Environment
	for rows.Next() {
		var e Environment
		var created, updated string
		if err := rows.Scan(&e.ID, &e.Name, &e.Host, &e.Port, &e.TLSEnabled, &e.MetadataJSON, &e.TimeoutSec, &created, &updated); err != nil {
			return nil, err
		}
		e.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		e.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
		envs = append(envs, e)
	}
	return envs, nil
}

func GetEnvironment(db *sql.DB, id int64) (*Environment, error) {
	row := db.QueryRow("SELECT id, name, host, port, tls_enabled, metadata_json, timeout_sec, created_at, updated_at FROM environments WHERE id = ?", id)
	var e Environment
	var created, updated string
	if err := row.Scan(&e.ID, &e.Name, &e.Host, &e.Port, &e.TLSEnabled, &e.MetadataJSON, &e.TimeoutSec, &created, &updated); err != nil {
		return nil, err
	}
	e.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
	e.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
	return &e, nil
}

func InsertEnvironment(db *sql.DB, e *Environment) (int64, error) {
	res, err := db.Exec(`INSERT INTO environments (name, host, port, tls_enabled, metadata_json, timeout_sec, created_at, updated_at) 
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		e.Name, e.Host, e.Port, e.TLSEnabled, e.MetadataJSON, e.TimeoutSec)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func UpdateEnvironment(db *sql.DB, e *Environment) error {
	_, err := db.Exec(`UPDATE environments SET name = ?, host = ?, port = ?, tls_enabled = ?, metadata_json = ?, timeout_sec = ?, updated_at = CURRENT_TIMESTAMP 
		WHERE id = ?`,
		e.Name, e.Host, e.Port, e.TLSEnabled, e.MetadataJSON, e.TimeoutSec, e.ID)
	return err
}

func DeleteEnvironment(db *sql.DB, id int64) error {
	_, err := db.Exec("DELETE FROM environments WHERE id = ?", id)
	return err
}

// CRUD for Examples
func GetExamples(db *sql.DB, methodID int64) ([]RequestExample, error) {
	rows, err := db.Query(`SELECT id, method_id, name, request_json, metadata_json, response_example_json, batch_result_json, created_at, updated_at 
		FROM request_examples WHERE method_id = ? ORDER BY name`, methodID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var examples []RequestExample
	for rows.Next() {
		var ex RequestExample
		var created, updated string
		if err := rows.Scan(&ex.ID, &ex.MethodID, &ex.Name, &ex.RequestJSON, &ex.MetadataJSON, &ex.ResponseExampleJSON, &ex.BatchResultJSON, &created, &updated); err != nil {
			return nil, err
		}
		ex.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		ex.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
		examples = append(examples, ex)
	}
	return examples, nil
}

func GetProjectExamples(db *sql.DB, projectID int64) ([]RequestExample, error) {
	rows, err := db.Query(`SELECT re.id, re.method_id, re.name, re.request_json, re.metadata_json, re.response_example_json, re.batch_result_json, re.created_at, re.updated_at 
		FROM request_examples re
		JOIN rpc_methods m ON re.method_id = m.id
		WHERE m.project_id = ? AND m.is_active = 1 ORDER BY re.name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var examples []RequestExample
	for rows.Next() {
		var ex RequestExample
		var created, updated string
		if err := rows.Scan(&ex.ID, &ex.MethodID, &ex.Name, &ex.RequestJSON, &ex.MetadataJSON, &ex.ResponseExampleJSON, &ex.BatchResultJSON, &created, &updated); err != nil {
			return nil, err
		}
		ex.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		ex.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
		examples = append(examples, ex)
	}
	return examples, nil
}

func InsertExample(db *sql.DB, ex *RequestExample) (int64, error) {
	res, err := db.Exec(`INSERT INTO request_examples (method_id, name, request_json, metadata_json, response_example_json, batch_result_json, created_at, updated_at) 
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		ex.MethodID, ex.Name, ex.RequestJSON, ex.MetadataJSON, ex.ResponseExampleJSON, ex.BatchResultJSON)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func UpdateExample(db *sql.DB, ex *RequestExample) error {
	_, err := db.Exec(`UPDATE request_examples SET name = ?, request_json = ?, metadata_json = ?, response_example_json = ?, batch_result_json = ?, updated_at = CURRENT_TIMESTAMP 
		WHERE id = ?`,
		ex.Name, ex.RequestJSON, ex.MetadataJSON, ex.ResponseExampleJSON, ex.BatchResultJSON, ex.ID)
	return err
}

func DeleteExample(db *sql.DB, id int64) error {
	_, err := db.Exec("DELETE FROM request_examples WHERE id = ?", id)
	return err
}

// CRUD for Call History
func InsertCallHistory(db *sql.DB, ch *CallHistory) (int64, error) {
	isBatch := 0
	if ch.IsBatch {
		isBatch = 1
	}
	res, err := db.Exec(`INSERT INTO call_history 
		(method_id, environment_id, request_json, metadata_json, response_json, grpc_status, error_message, elapsed_ms, is_batch, batch_summary, created_at) 
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		ch.MethodID, ch.EnvironmentID, ch.RequestJSON, ch.MetadataJSON, ch.ResponseJSON, ch.GRPCStatus, ch.ErrorMessage, ch.ElapsedMS, isBatch, ch.BatchSummary)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InsertCallHistoriesTx 在单个事务中批量写入调用历史，避免并发请求逐条写库影响耗时统计
func InsertCallHistoriesTx(db *sql.DB, histories []*CallHistory) error {
	if len(histories) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction for batch history insert: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO call_history 
		(method_id, environment_id, request_json, metadata_json, response_json, grpc_status, error_message, elapsed_ms, is_batch, batch_summary, created_at) 
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`)
	if err != nil {
		return fmt.Errorf("failed to prepare batch history statement: %w", err)
	}
	defer stmt.Close()

	for _, ch := range histories {
		if ch == nil {
			continue
		}
		isBatch := 0
		if ch.IsBatch {
			isBatch = 1
		}
		if _, err := stmt.Exec(ch.MethodID, ch.EnvironmentID, ch.RequestJSON, ch.MetadataJSON, ch.ResponseJSON, ch.GRPCStatus, ch.ErrorMessage, ch.ElapsedMS, isBatch, ch.BatchSummary); err != nil {
			return fmt.Errorf("failed to insert batch call history record: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit batch history transaction: %w", err)
	}
	return nil
}

func GetCallHistory(db *sql.DB, projectID, envID int64, statusFilter string, limit int) ([]CallHistory, error) {
	query := `SELECT h.id, h.method_id, h.environment_id, h.request_json, h.metadata_json, h.response_json, h.grpc_status, h.error_message, h.elapsed_ms, h.is_batch, h.batch_summary, h.created_at,
		p.name as project_name, m.service_name, m.method_name, IFNULL(e.name, 'Unknown') as environment_name
		FROM call_history h
		JOIN rpc_methods m ON h.method_id = m.id
		JOIN proto_projects p ON m.project_id = p.id
		LEFT JOIN environments e ON h.environment_id = e.id
		WHERE 1=1`
	var args []interface{}

	if projectID > 0 {
		query += " AND m.project_id = ?"
		args = append(args, projectID)
	}
	if envID > 0 {
		query += " AND h.environment_id = ?"
		args = append(args, envID)
	}
	if statusFilter != "" {
		if statusFilter == "OK" {
			query += " AND h.grpc_status = 'OK'"
		} else {
			query += " AND h.grpc_status != 'OK'"
		}
	}

	query += " ORDER BY h.created_at DESC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var history []CallHistory
	for rows.Next() {
		var h CallHistory
		var isBatchInt int
		var created string
		err := rows.Scan(
			&h.ID, &h.MethodID, &h.EnvironmentID, &h.RequestJSON, &h.MetadataJSON, &h.ResponseJSON,
			&h.GRPCStatus, &h.ErrorMessage, &h.ElapsedMS, &isBatchInt, &h.BatchSummary, &created,
			&h.ProjectName, &h.ServiceName, &h.MethodName, &h.EnvironmentName,
		)
		if err != nil {
			return nil, err
		}
		h.IsBatch = isBatchInt == 1
		h.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		history = append(history, h)
	}
	return history, nil
}

func ClearCallHistory(db *sql.DB) error {
	_, err := db.Exec("DELETE FROM call_history")
	return err
}

type ProjectEnvConfig struct {
	ID            int64  `json:"id"`
	ProjectID     int64  `json:"project_id"`
	EnvironmentID int64  `json:"environment_id"`
	Port          int    `json:"port"`
	BasePath      string `json:"base_path"`
}

func GetProjectEnvConfigs(db *sql.DB, envID int64) ([]ProjectEnvConfig, error) {
	rows, err := db.Query("SELECT id, project_id, environment_id, port, base_path FROM project_env_configs WHERE environment_id = ?", envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var configs []ProjectEnvConfig
	for rows.Next() {
		var c ProjectEnvConfig
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.EnvironmentID, &c.Port, &c.BasePath); err != nil {
			return nil, err
		}
		configs = append(configs, c)
	}
	return configs, nil
}

func SaveProjectEnvConfig(db *sql.DB, c *ProjectEnvConfig) error {
	_, err := db.Exec(`INSERT INTO project_env_configs (project_id, environment_id, port, base_path) 
		VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, environment_id) DO UPDATE SET port=excluded.port, base_path=excluded.base_path`,
		c.ProjectID, c.EnvironmentID, c.Port, c.BasePath)
	return err
}

func GetProjectEnvConfig(db *sql.DB, projectID int64, envID int64) (*ProjectEnvConfig, error) {
	row := db.QueryRow("SELECT id, project_id, environment_id, port, base_path FROM project_env_configs WHERE project_id = ? AND environment_id = ?", projectID, envID)
	var c ProjectEnvConfig
	err := row.Scan(&c.ID, &c.ProjectID, &c.EnvironmentID, &c.Port, &c.BasePath)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// GetProjectVersions 查询指定项目的所有版本列表（按创建时间倒序）
func GetProjectVersions(db *sql.DB, projectID int64) ([]ProjectVersion, error) {
	rows, err := db.Query(`SELECT v.id, v.project_id, v.version, v.source_type, v.source_name, v.file_count, v.method_count,
		CASE WHEN p.current_version_id = v.id THEN 1 ELSE 0 END AS is_current,
		v.created_at, v.updated_at
		FROM project_versions v
		JOIN proto_projects p ON v.project_id = p.id
		WHERE v.project_id = ?
		ORDER BY v.id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var versions []ProjectVersion
	for rows.Next() {
		var v ProjectVersion
		var isCurr int
		var created, updated string
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.Version, &v.SourceType, &v.SourceName, &v.FileCount, &v.MethodCount, &isCurr, &created, &updated); err != nil {
			return nil, err
		}
		v.IsCurrent = isCurr == 1
		v.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		v.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
		versions = append(versions, v)
	}
	return versions, nil
}

// GetProjectVersion 查询单个版本详情（包含原始文件内容与方法快照）
func GetProjectVersion(db *sql.DB, versionID int64) (*ProjectVersion, error) {
	row := db.QueryRow(`SELECT v.id, v.project_id, v.version, v.source_type, v.source_name, v.raw_content, v.methods_snapshot_json,
		v.file_count, v.method_count,
		CASE WHEN p.current_version_id = v.id THEN 1 ELSE 0 END AS is_current,
		v.created_at, v.updated_at
		FROM project_versions v
		JOIN proto_projects p ON v.project_id = p.id
		WHERE v.id = ?`, versionID)
	var v ProjectVersion
	var isCurr int
	var created, updated string
	if err := row.Scan(&v.ID, &v.ProjectID, &v.Version, &v.SourceType, &v.SourceName, &v.RawContent, &v.MethodsSnapshotJSON, &v.FileCount, &v.MethodCount, &isCurr, &created, &updated); err != nil {
		return nil, err
	}
	v.IsCurrent = isCurr == 1
	v.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
	v.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
	return &v, nil
}

// GetProjectVersionIDs 查询项目下的全部版本 ID，用于删除项目时清理内存缓存
func GetProjectVersionIDs(db *sql.DB, projectID int64) ([]int64, error) {
	rows, err := db.Query("SELECT id FROM project_versions WHERE project_id = ?", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// GetVersionFiles 查询某个版本保存的所有 .proto 源码文件
func GetVersionFiles(db *sql.DB, versionID int64) ([]ProjectVersionFile, error) {
	rows, err := db.Query(`SELECT id, project_id, version_id, relative_path, content, content_hash, has_service, created_at
		FROM project_version_files WHERE version_id = ? ORDER BY relative_path ASC`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []ProjectVersionFile
	for rows.Next() {
		var f ProjectVersionFile
		var hasSvc int
		var created string
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.VersionID, &f.RelativePath, &f.Content, &f.ContentHash, &hasSvc, &created); err != nil {
			return nil, err
		}
		f.HasService = hasSvc == 1
		f.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		files = append(files, f)
	}
	return files, nil
}

// RenameProjectVersion 修改指定版本的版本号（同项目内唯一）
func RenameProjectVersion(db *sql.DB, projectID, versionID int64, newVersion string) (*ProjectVersion, error) {
	trimmed := strings.TrimSpace(newVersion)
	if trimmed == "" {
		return nil, fmt.Errorf("version name cannot be empty")
	}
	if len([]rune(trimmed)) > 64 {
		return nil, fmt.Errorf("version name cannot exceed 64 characters")
	}

	// 校验目标版本归属
	var ownerProjID int64
	if err := db.QueryRow("SELECT project_id FROM project_versions WHERE id = ?", versionID).Scan(&ownerProjID); err != nil {
		return nil, fmt.Errorf("project version not found: %w", err)
	}
	if ownerProjID != projectID {
		return nil, fmt.Errorf("version %d does not belong to project %d", versionID, projectID)
	}

	// 校验同项目内重名冲突
	var dupCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM project_versions WHERE project_id = ? AND version = ? AND id != ?", projectID, trimmed, versionID).Scan(&dupCount); err != nil {
		return nil, err
	}
	if dupCount > 0 {
		return nil, fmt.Errorf("version %q already exists in this project", trimmed)
	}

	if _, err := db.Exec("UPDATE project_versions SET version = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND project_id = ?", trimmed, versionID, projectID); err != nil {
		return nil, fmt.Errorf("failed to rename project version: %w", err)
	}
	return GetProjectVersion(db, versionID)
}

// DeleteProjectVersion 删除指定历史版本（禁止直接删除当前正在使用的激活版本）
func DeleteProjectVersion(db *sql.DB, projectID, versionID int64) error {
	var ownerProjID int64
	if err := db.QueryRow("SELECT project_id FROM project_versions WHERE id = ?", versionID).Scan(&ownerProjID); err != nil {
		return fmt.Errorf("project version not found: %w", err)
	}
	if ownerProjID != projectID {
		return fmt.Errorf("version %d does not belong to project %d", versionID, projectID)
	}

	var currentVersionID int64
	if err := db.QueryRow("SELECT current_version_id FROM proto_projects WHERE id = ?", projectID).Scan(&currentVersionID); err != nil {
		return fmt.Errorf("project not found: %w", err)
	}
	if currentVersionID == versionID {
		return fmt.Errorf("cannot delete the currently active version; switch to another version first")
	}

	if _, err := db.Exec("DELETE FROM project_versions WHERE id = ? AND project_id = ?", versionID, projectID); err != nil {
		return fmt.Errorf("failed to delete project version: %w", err)
	}
	return nil
}

// ResolveVersionNameTx 解析并校验版本号：若传入为空则默认使用当前毫秒时间戳并自动避让冲突
func ResolveVersionNameTx(tx *sql.Tx, projectID int64, requested string) (string, error) {
	trimmed := strings.TrimSpace(requested)
	if trimmed != "" {
		if len([]rune(trimmed)) > 64 {
			return "", fmt.Errorf("version name cannot exceed 64 characters")
		}
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM project_versions WHERE project_id = ? AND version = ?", projectID, trimmed).Scan(&count); err != nil {
			return "", err
		}
		if count > 0 {
			return "", fmt.Errorf("version %q already exists in this project", trimmed)
		}
		return trimmed, nil
	}

	// 默认使用当前时间的毫秒时间戳，若同毫秒内连续写入则递增 1 ms 保证唯一
	candidate := time.Now().UnixMilli()
	for i := 0; i < 1000; i++ {
		verStr := strconv.FormatInt(candidate, 10)
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM project_versions WHERE project_id = ? AND version = ?", projectID, verStr).Scan(&count); err != nil {
			return "", err
		}
		if count == 0 {
			return verStr, nil
		}
		candidate++
	}
	return "", fmt.Errorf("failed to generate unique version timestamp")
}

// InsertProjectVersionTx 在事务中插入一条项目版本记录
func InsertProjectVersionTx(tx *sql.Tx, v *ProjectVersion) (int64, error) {
	res, err := tx.Exec(`INSERT INTO project_versions 
		(project_id, version, source_type, source_name, raw_content, methods_snapshot_json, file_count, method_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		v.ProjectID, v.Version, v.SourceType, v.SourceName, v.RawContent, v.MethodsSnapshotJSON, v.FileCount, v.MethodCount)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InsertVersionFilesTx 在事务中批量插入某个版本的 .proto 源码文件
func InsertVersionFilesTx(tx *sql.Tx, files []ProjectVersionFile) error {
	if len(files) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`INSERT INTO project_version_files 
		(project_id, version_id, relative_path, content, content_hash, has_service, created_at)
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, f := range files {
		hasSvc := 0
		if f.HasService {
			hasSvc = 1
		}
		if _, err := stmt.Exec(f.ProjectID, f.VersionID, f.RelativePath, f.Content, f.ContentHash, hasSvc); err != nil {
			return err
		}
	}
	return nil
}

// SyncProjectMethodsTx 在事务中按目标版本方法列表同步 rpc_methods 的激活状态，
// 保留既有方法 ID 与关联的 request_examples / call_history，不物理删除未命中方法。
func SyncProjectMethodsTx(tx *sql.Tx, projectID int64, methods []RPCMethod) error {
	rows, err := tx.Query(`SELECT id, package_name, service_name, method_name FROM rpc_methods WHERE project_id = ?`, projectID)
	if err != nil {
		return err
	}

	type methodKey struct {
		pkg string
		svc string
		mth string
	}
	existingMap := make(map[methodKey]int64)
	for rows.Next() {
		var id int64
		var pkg, svc, mth string
		if err := rows.Scan(&id, &pkg, &svc, &mth); err != nil {
			rows.Close()
			return err
		}
		existingMap[methodKey{pkg: pkg, svc: svc, mth: mth}] = id
	}
	rows.Close()

	matchedIDs := make(map[int64]bool)
	for _, m := range methods {
		key := methodKey{pkg: m.PackageName, svc: m.ServiceName, mth: m.MethodName}
		if oldID, exists := existingMap[key]; exists {
			_, err := tx.Exec(`UPDATE rpc_methods 
				SET request_type = ?, response_type = ?, client_streaming = ?, server_streaming = ?, is_active = 1 
				WHERE id = ?`,
				m.RequestType, m.ResponseType, m.ClientStreaming, m.ServerStreaming, oldID)
			if err != nil {
				return err
			}
			matchedIDs[oldID] = true
		} else {
			res, err := tx.Exec(`INSERT INTO rpc_methods 
				(project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming, is_active) 
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
				projectID, m.PackageName, m.ServiceName, m.MethodName, m.RequestType, m.ResponseType, m.ClientStreaming, m.ServerStreaming)
			if err != nil {
				return err
			}
			if newID, err := res.LastInsertId(); err == nil {
				matchedIDs[newID] = true
			}
		}
	}

	// 将不在目标版本中的旧方法软停用，避免触发级联删除丢失用户样例与调用历史
	for _, oldID := range existingMap {
		if !matchedIDs[oldID] {
			if _, err := tx.Exec("UPDATE rpc_methods SET is_active = 0 WHERE id = ?", oldID); err != nil {
				return err
			}
		}
	}
	return nil
}
