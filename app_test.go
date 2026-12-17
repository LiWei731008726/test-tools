package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"grpc-workbench/internal/db"
	"grpc-workbench/internal/proto"

	"github.com/jhump/protoreflect/dynamic"
	"google.golang.org/grpc"
	grpcmetadata "google.golang.org/grpc/metadata"
)

// RawMessage allows us to serve any dynamic gRPC calls without static code generation in tests
type RawMessage struct {
	Bytes []byte
}

func (m *RawMessage) Reset()         { m.Bytes = nil }
func (m *RawMessage) String() string { return fmt.Sprintf("RawMessage(%d bytes)", len(m.Bytes)) }
func (m *RawMessage) ProtoMessage()  {}

func (m *RawMessage) Marshal() ([]byte, error) {
	return m.Bytes, nil
}

func (m *RawMessage) Unmarshal(b []byte) error {
	m.Bytes = make([]byte, len(b))
	copy(m.Bytes, b)
	return nil
}

func TestEndToEndgrpcWorkbench(t *testing.T) {
	// 1. Create a clean isolated temporary directory for the test database and proto projects
	tempDir, err := os.MkdirTemp("", "grpc-workbench-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 2. Define a simple test proto
	protoContent := `
syntax = "proto3";
package greeter;

message HelloRequest {
  string name = 1;
}

message HelloReply {
  string message = 1;
}

service GreeterService {
  rpc SayHello (HelloRequest) returns (HelloReply);
}
`
	protoB64 := base64.StdEncoding.EncodeToString([]byte(protoContent))

	// 3. Import the proto project
	proj, err := app.ImportProtoProject("Greeter Project", "greeter.proto", protoB64, "")
	if err != nil {
		t.Fatalf("failed to import proto project: %v", err)
	}
	if proj.RootPath != "" {
		t.Errorf("expected empty RootPath when stored in DB, got %q", proj.RootPath)
	}
	if entries, readErr := os.ReadDir(projectsDir); readErr == nil && len(entries) != 0 {
		t.Errorf("expected no files written to projectsDir, found %d entries", len(entries))
	}

	if proj.Name != "Greeter Project" {
		t.Errorf("expected project name 'Greeter Project', got %q", proj.Name)
	}

	// 4. Verify DB records for projects and methods
	projectsList, err := app.GetProtoProjects()
	if err != nil {
		t.Fatalf("failed to get projects list: %v", err)
	}
	if len(projectsList) != 1 {
		t.Fatalf("expected 1 project, got %d", len(projectsList))
	}

	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil {
		t.Fatalf("failed to get rpc methods: %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("expected 1 method, got %d", len(methods))
	}

	method := methods[0]
	if method.MethodName != "SayHello" || method.ServiceName != "GreeterService" || method.PackageName != "greeter" {
		t.Errorf("unexpected method metadata: %+v", method)
	}

	// 5. Generate template request JSON and check it
	template, err := app.GenerateRequestTemplate(method.ID)
	if err != nil {
		t.Fatalf("failed to generate request template: %v", err)
	}
	if !strings.Contains(template, `"name": ""`) {
		t.Errorf("expected request template to contain 'name' field, got: %s", template)
	}

	// 6. Start dynamic mock gRPC server on a random port
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on random port: %v", err)
	}
	defer lis.Close()
	serverAddr := lis.Addr().(*net.TCPAddr)

	// Parse proto from memory to get descriptors for the server
	verID, srcFiles, err := app.loadProjectVersionProtoFiles(proj)
	if err != nil {
		t.Fatalf("failed to load proto files from DB: %v", err)
	}
	md, err := proto.GetMethodDescriptorFromFiles(verID, srcFiles, "greeter", "GreeterService", "SayHello")
	if err != nil {
		t.Fatalf("failed to parse proto from memory: %v", err)
	}
	inputDesc := md.GetInputType()
	outputDesc := md.GetOutputType()

	grpcServer := grpc.NewServer()

	// Service handler
	handler := func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
		reqRaw := &RawMessage{}
		if err := dec(reqRaw); err != nil {
			return nil, err
		}

		reqMsg := dynamic.NewMessage(inputDesc)
		if err := reqMsg.Unmarshal(reqRaw.Bytes); err != nil {
			return nil, err
		}

		name := reqMsg.GetFieldByName("name").(string)

		resMsg := dynamic.NewMessage(outputDesc)
		resMsg.SetFieldByName("message", "Hello "+name+" from test server!")
		resBytes, err := resMsg.Marshal()
		if err != nil {
			return nil, err
		}

		return &RawMessage{Bytes: resBytes}, nil
	}

	serviceDesc := &grpc.ServiceDesc{
		ServiceName: "greeter.GreeterService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "SayHello",
				Handler:    handler,
			},
		},
		Streams:  []grpc.StreamDesc{},
		Metadata: "greeter.proto",
	}

	grpcServer.RegisterService(serviceDesc, struct{}{})

	go func() {
		_ = grpcServer.Serve(lis)
	}()
	defer grpcServer.Stop()

	// 7. Save environment configuration with a custom env variable
	env, err := app.SaveEnvironment(0, "Test Env", serverAddr.IP.String(), serverAddr.Port, false, `{"test_name": "Antigravity-Variable"}`, 30)
	if err != nil {
		t.Fatalf("failed to save environment: %v", err)
	}

	// 8. Invoke dynamic gRPC call using placeholders
	requestBody := `{"name": "Hello {{test_name}} with UUID {{uuid}}"}`
	historyRecord, err := app.InvokeGRPC(method.ID, env.ID, requestBody, "{}")
	if err != nil {
		t.Fatalf("failed to invoke grpc: %v", err)
	}

	if historyRecord.GRPCStatus != "OK" {
		t.Errorf("expected gRPC status 'OK', got %q. Error: %s", historyRecord.GRPCStatus, historyRecord.ErrorMessage)
	}

	// Verify response body contents
	var responseMap map[string]interface{}
	if err := json.Unmarshal([]byte(historyRecord.ResponseJSON), &responseMap); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}

	expectedPrefix := "Hello Hello Antigravity-Variable with UUID "
	expectedSuffix := " from test server!"
	msgVal, ok := responseMap["message"].(string)
	if !ok || !strings.HasPrefix(msgVal, expectedPrefix) || !strings.HasSuffix(msgVal, expectedSuffix) {
		t.Errorf("unexpected message in response: %q (expected to start with %q and end with %q)", msgVal, expectedPrefix, expectedSuffix)
	}

	// Extract the UUID part from the message
	uuidStr := strings.TrimSuffix(strings.TrimPrefix(msgVal, expectedPrefix), expectedSuffix)
	uuidMatch := regexp.MustCompile(`^[a-f0-9\-]{36}$`).MatchString(uuidStr)
	if !uuidMatch {
		t.Errorf("expected a valid UUID in response message, got: %q", uuidStr)
	}

	// 9. Verify history logging in database
	histories, err := app.GetCallHistory(proj.ID, env.ID, "", 10)
	if err != nil {
		t.Fatalf("failed to query history: %v", err)
	}
	if len(histories) != 1 {
		t.Errorf("expected 1 history entry, got %d", len(histories))
	} else {
		h := histories[0]
		if h.MethodID != method.ID || h.GRPCStatus != "OK" || h.ProjectName != "Greeter Project" {
			t.Errorf("unexpected history record content: %+v", h)
		}
	}

	// 10. Test cascade deletion
	err = app.DeleteProtoProject(proj.ID)
	if err != nil {
		t.Fatalf("failed to delete project: %v", err)
	}

	// Verify no files remain in projectsDir
	if entries, readErr := os.ReadDir(projectsDir); readErr == nil && len(entries) != 0 {
		t.Errorf("expected empty projectsDir after deletion, found %d entries", len(entries))
	}

	// Verify methods are deleted from DB
	methodsAfterDelete, err := app.GetRPCMethods(proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods after delete: %v", err)
	}
	if len(methodsAfterDelete) != 0 {
		t.Errorf("expected 0 methods after deletion, got %d", len(methodsAfterDelete))
	}

	// Verify history is deleted from DB
	historiesAfterDelete, err := app.GetCallHistory(proj.ID, 0, "", 10)
	if err != nil {
		t.Fatalf("failed to query history after delete: %v", err)
	}
	if len(historiesAfterDelete) != 0 {
		t.Errorf("expected 0 history entries after project delete, got %d", len(historiesAfterDelete))
	}
}

func TestHasServiceDefinition(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{
			name: "has service",
			content: `
				syntax = "proto3";
				package test;
				service MyService {
					rpc Call (Req) returns (Resp);
				}
			`,
			want: true,
		},
		{
			name: "no service, only message",
			content: `
				syntax = "proto3";
				package test;
				message MyMessage {
					string name = 1;
				}
			`,
			want: false,
		},
		{
			name: "service inside comments",
			content: `
				syntax = "proto3";
				package test;
				// service MyService {
				//	 rpc Call (Req) returns (Resp);
				// }
				/*
				service AnotherService {
				}
				*/
				message MyMessage {
					string name = 1;
				}
			`,
			want: false,
		},
		{
			name: "service in strings",
			content: `
				syntax = "proto3";
				package test;
				message MyMessage {
					string text = 1; // "service MyService {"
				}
			`,
			want: false,
		},
	}

	tempDir, err := os.MkdirTemp("", "grpc-workbench-test-parser-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpFile := filepath.Join(tempDir, tt.name+".proto")
			if err := os.WriteFile(tmpFile, []byte(tt.content), 0644); err != nil {
				t.Fatalf("failed to write tmp file: %v", err)
			}
			got := proto.HasServiceDefinition(tmpFile)
			if got != tt.want {
				t.Errorf("HasServiceDefinition() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTemplateRendering(t *testing.T) {
	envVars := map[string]string{
		"name":  "Antigravity",
		"token": "secret123",
	}

	tests := []struct {
		name     string
		input    string
		contains []string
		missing  []string
	}{
		{
			name:     "replace env var",
			input:    `{"user": "{{name}}", "auth": "{{token}}"}`,
			contains: []string{`"user": "Antigravity"`, `"auth": "secret123"`},
		},
		{
			name:     "replace uuid",
			input:    `{"id": "{{uuid}}"}`,
			contains: []string{`"id": "`}, // should generate a UUID
			missing:  []string{`{{uuid}}`},
		},
		{
			name:     "unresolved placeholder",
			input:    `{"key": "{{missing}}"}`,
			contains: []string{`{"key": "{{missing}}"}`},
		},
		{
			name:     "spaces in placeholder",
			input:    `{"uuid": "{{ uuid }}", "name": "{{ name }}"}`,
			contains: []string{`"name": "Antigravity"`},
			missing:  []string{`{{ uuid }}`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderTemplate(tt.input, envVars)
			for _, c := range tt.contains {
				if !strings.Contains(got, c) {
					t.Errorf("expected output to contain %q, got: %s", c, got)
				}
			}
			for _, m := range tt.missing {
				if strings.Contains(got, m) {
					t.Errorf("expected output NOT to contain %q, got: %s", m, got)
				}
			}
		})
	}
}

func TestTemplateRenderingMultipleUUIDs(t *testing.T) {
	input := `{"id1": "{{uuid}}", "id2": "{{uuid}}"}`
	output := renderTemplate(input, nil)

	// Extract the UUIDs
	re := regexp.MustCompile(`[a-f0-9\-]{36}`)
	uuids := re.FindAllString(output, -1)

	if len(uuids) != 2 {
		t.Fatalf("expected 2 UUIDs, got: %v", uuids)
	}

	if uuids[0] == uuids[1] {
		t.Errorf("expected different UUIDs, got identical: %s", uuids[0])
	}
}

func TestUpdateProtoProject(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-workbench-update-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 1. Initial proto files with two methods
	protoV1 := `
syntax = "proto3";
package math;
service MathService {
  rpc Add (AddRequest) returns (AddReply);
  rpc Subtract (SubRequest) returns (SubReply);
}
message AddRequest { int32 a = 1; int32 b = 2; }
message AddReply { int32 result = 1; }
message SubRequest { int32 a = 1; int32 b = 2; }
message SubReply { int32 result = 1; }
`
	protoV1B64 := base64.StdEncoding.EncodeToString([]byte(protoV1))

	proj, err := app.ImportProtoProject("Math Project", "math.proto", protoV1B64, "")
	if err != nil {
		t.Fatalf("failed to import: %v", err)
	}

	// Fetch methods to check IDs
	methodsV1, err := app.GetRPCMethods(proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods: %v", err)
	}
	if len(methodsV1) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(methodsV1))
	}

	var addMethodID, subMethodID int64
	for _, m := range methodsV1 {
		if m.MethodName == "Add" {
			addMethodID = m.ID
		} else if m.MethodName == "Subtract" {
			subMethodID = m.ID
		}
	}

	// Save an example for "Add" method to verify persistence
	_, err = app.SaveExample(0, addMethodID, "Add Positive Numbers", `{"a": 5, "b": 10}`, "{}", "", "")
	if err != nil {
		t.Fatalf("failed to save example: %v", err)
	}

	// Save an example for "Subtract" method
	_, err = app.SaveExample(0, subMethodID, "Sub Example", `{"a": 10, "b": 5}`, "{}", "", "")
	if err != nil {
		t.Fatalf("failed to save example: %v", err)
	}

	// 2. Updated proto: Delete "Subtract", update "Add" (change req type or just keep it), and add "Multiply"
	protoV2 := `
syntax = "proto3";
package math;
service MathService {
  rpc Add (AddRequest) returns (AddReply);
  rpc Multiply (MulRequest) returns (MulReply);
}
message AddRequest { int32 a = 1; int32 b = 2; }
message AddReply { int32 result = 1; }
message MulRequest { int32 a = 1; int32 b = 2; }
message MulReply { int32 result = 1; }
`
	protoV2B64 := base64.StdEncoding.EncodeToString([]byte(protoV2))

	// Perform the update
	updatedProj, err := app.UpdateProtoProject(proj.ID, "math.proto", protoV2B64, "")
	if err != nil {
		t.Fatalf("failed to update project: %v", err)
	}

	if updatedProj.ID != proj.ID {
		t.Errorf("expected project ID to remain %d, got %d", proj.ID, updatedProj.ID)
	}
	if updatedProj.RootPath != "" {
		t.Errorf("expected empty RootPath after DB update, got %q", updatedProj.RootPath)
	}
	if updatedProj.CurrentVersionID == proj.CurrentVersionID {
		t.Errorf("expected new CurrentVersionID after update, still %d", updatedProj.CurrentVersionID)
	}
	if entries, readErr := os.ReadDir(projectsDir); readErr == nil && len(entries) != 0 {
		t.Errorf("expected no directories in projectsDir, found %d", len(entries))
	}

	// Fetch updated methods
	methodsV2, err := app.GetRPCMethods(proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods after update: %v", err)
	}
	if len(methodsV2) != 2 {
		t.Fatalf("expected 2 methods (Add, Multiply) after update, got %d", len(methodsV2))
	}

	var newAddMethodID, multiplyMethodID int64
	var foundSubtract bool
	for _, m := range methodsV2 {
		if m.MethodName == "Add" {
			newAddMethodID = m.ID
		} else if m.MethodName == "Multiply" {
			multiplyMethodID = m.ID
		} else if m.MethodName == "Subtract" {
			foundSubtract = true
		}
	}

	if foundSubtract {
		t.Error("Subtract method was not deleted")
	}

	if newAddMethodID != addMethodID {
		t.Errorf("expected Add method ID to remain %d, got %d", addMethodID, newAddMethodID)
	}

	if multiplyMethodID == 0 {
		t.Error("Multiply method was not inserted")
	}

	// 3. Verify examples
	// "Add" example should be preserved because its method ID was preserved
	addExamples, err := app.GetExamples(addMethodID)
	if err != nil {
		t.Fatalf("failed to get examples for Add: %v", err)
	}
	if len(addExamples) != 1 || addExamples[0].Name != "Add Positive Numbers" {
		t.Errorf("expected Add example to be preserved, got: %+v", addExamples)
	}

	// "Subtract" is soft-deactivated in v2 so active project examples only contain Add, while Subtract example stays preserved for rollback
	activeExamples, err := app.GetProjectExamples(proj.ID)
	if err != nil {
		t.Fatalf("failed to get active project examples: %v", err)
	}
	if len(activeExamples) != 1 || activeExamples[0].Name != "Add Positive Numbers" {
		t.Errorf("expected only Add example to be active in v2, got: %+v", activeExamples)
	}
	subExamples, err := app.GetExamples(subMethodID)
	if err != nil || len(subExamples) != 1 {
		t.Errorf("expected Subtract example to be preserved for version rollback, got %d (err=%v)", len(subExamples), err)
	}
}

func TestZipExportAndImport(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-workbench-zip-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 1. Import a proto project
	protoContent := `
syntax = "proto3";
package math;
service MathService {
  rpc Add (AddRequest) returns (AddReply);
}
message AddRequest { int32 a = 1; int32 b = 2; }
message AddReply { int32 result = 1; }
`
	protoB64 := base64.StdEncoding.EncodeToString([]byte(protoContent))
	proj, err := app.ImportProtoProject("Math Project", "math.proto", protoB64, "")
	if err != nil {
		t.Fatalf("failed to import project: %v", err)
	}

	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods: %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("expected 1 method, got %d", len(methods))
	}
	method := methods[0]

	// 2. Save some request examples
	_, err = app.SaveExample(0, method.ID, "Example 1", `{"a": 1, "b": 2}`, "{}", `{"result": 3}`, "")
	if err != nil {
		t.Fatalf("failed to save example 1: %v", err)
	}
	_, err = app.SaveExample(0, method.ID, "Example 2", `{"a": 10, "b": 20}`, "{}", `{"result": 30}`, "")
	if err != nil {
		t.Fatalf("failed to save example 2: %v", err)
	}

	// 3. Export project as ZIP
	zipB64, err := app.ExportProtoProjectZip(proj.ID)
	if err != nil {
		t.Fatalf("failed to export zip: %v", err)
	}

	if zipB64 == "" {
		t.Fatal("exported zip is empty")
	}

	// 4. Delete the project
	err = app.DeleteProtoProject(proj.ID)
	if err != nil {
		t.Fatalf("failed to delete project: %v", err)
	}

	// 5. Import the project using the exported ZIP
	newProj, err := app.ImportProtoProject("Restored Math Project", "math_export.zip", zipB64, "")
	if err != nil {
		t.Fatalf("failed to import ZIP: %v", err)
	}

	if newProj.Name != "Restored Math Project" {
		t.Errorf("expected restored project name 'Restored Math Project', got %q", newProj.Name)
	}

	// Verify methods are imported
	newMethods, err := app.GetRPCMethods(newProj.ID)
	if err != nil {
		t.Fatalf("failed to get methods after restore: %v", err)
	}
	if len(newMethods) != 1 {
		t.Fatalf("expected 1 method after restore, got %d", len(newMethods))
	}
	newMethod := newMethods[0]

	// Verify examples are imported
	newExamples, err := app.GetExamples(newMethod.ID)
	if err != nil {
		t.Fatalf("failed to get examples after restore: %v", err)
	}
	if len(newExamples) != 2 {
		t.Errorf("expected 2 examples after restore, got %d", len(newExamples))
	}

	// Verify example contents
	names := map[string]bool{}
	for _, ex := range newExamples {
		names[ex.Name] = true
		if ex.Name == "Example 1" && (ex.RequestJSON != `{"a": 1, "b": 2}` || ex.ResponseExampleJSON != `{"result": 3}`) {
			t.Errorf("example 1 contents mismatched: %+v", ex)
		}
	}
	if !names["Example 1"] || !names["Example 2"] {
		t.Errorf("expected Example 1 and Example 2, got: %+v", newExamples)
	}
}

func TestImportProjectFromURL(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-workbench-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 1. Mock OpenAPI JSON HTTP server
	openapiData := `{
		"openapi": "3.0.0",
		"info": { "title": "Mock API" },
		"paths": {
			"/info": {
				"get": {
					"summary": "Get mock info",
					"tags": ["test"]
				}
			}
		}
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openapiData))
	}))
	defer server.Close()

	// 2. Import project via URL
	proj, err := app.ImportProjectFromURL("URL Project", server.URL, "restful", "")
	if err != nil {
		t.Fatalf("failed to import project from URL: %v", err)
	}

	if proj.Name != "URL Project" {
		t.Errorf("expected project name 'URL Project', got %q", proj.Name)
	}
	if proj.ProjectType != "restful" {
		t.Errorf("expected project type 'restful', got %q", proj.ProjectType)
	}

	// Verify methods are inserted in SQLite database
	methods, err := db.GetMethods(sqlDB, proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods: %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("expected 1 method, got %d", len(methods))
	}
	if methods[0].PackageName != "test" || methods[0].ServiceName != "/info" || !strings.Contains(methods[0].MethodName, "GET") {
		t.Errorf("unexpected method: %+v", methods[0])
	}
}

func TestUpdateProjectFromURL(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-workbench-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 1. Mock original project database entry
	proj, err := app.ImportRestfulProject("Test API Project", "orig.json", base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"info": { "title": "Orig API" },
		"paths": {
			"/users": {
				"get": { "summary": "Get users", "tags": ["user"] }
			}
		}
	}`)), "")
	if err != nil {
		t.Fatalf("failed to setup original project: %v", err)
	}

	// 2. Mock updated OpenAPI JSON server
	openapiData := `{
		"openapi": "3.0.0",
		"info": { "title": "Updated API" },
		"paths": {
			"/users": {
				"get": { "summary": "Get users updated", "tags": ["user"] }
			},
			"/admins": {
				"post": { "summary": "Create admin", "tags": ["admin"] }
			}
		}
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openapiData))
	}))
	defer server.Close()

	// 3. Update project via URL
	updatedProj, err := app.UpdateProjectFromURL(proj.ID, server.URL, "restful", "")
	if err != nil {
		t.Fatalf("failed to update project from URL: %v", err)
	}

	if updatedProj.Name != "Test API Project" {
		t.Errorf("expected project name to remain unchanged, got %q", updatedProj.Name)
	}

	// Verify methods are updated/added in database
	methods, err := db.GetMethods(sqlDB, proj.ID)
	if err != nil {
		t.Fatalf("failed to get methods: %v", err)
	}
	if len(methods) != 2 {
		t.Fatalf("expected 2 methods after update, got %d", len(methods))
	}

	var mGet, mPost db.RPCMethod
	for _, m := range methods {
		if strings.Contains(m.MethodName, "GET") {
			mGet = m
		} else if strings.Contains(m.MethodName, "POST") {
			mPost = m
		}
	}

	if mGet.ServiceName != "/users" || !strings.Contains(mGet.MethodName, "Get users updated") {
		t.Errorf("unexpected GET method after update: %+v", mGet)
	}
	if mPost.ServiceName != "/admins" || !strings.Contains(mPost.MethodName, "Create admin") {
		t.Errorf("unexpected POST method after update: %+v", mPost)
	}
}

func TestProjectEnvOverrides(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-workbench-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	defer sqlDB.Close()

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}

	// 1. Create a mock environment
	env, err := app.SaveEnvironment(0, "Test Env", "127.0.0.1", 8080, false, "{}", 10)
	if err != nil {
		t.Fatalf("failed to save environment: %v", err)
	}

	// 2. Create a mock RESTful project
	proj, err := app.ImportRestfulProject("JTL API", "api.json", base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"info": { "title": "JTL" },
		"paths": {
			"/statements": {
				"post": { "summary": "Create statement", "tags": ["stmt"] }
			}
		}
	}`)), "")
	if err != nil {
		t.Fatalf("failed to import restful project: %v", err)
	}

	// 3. Save overrides (Port: 9899, BasePath: "/statement-query-service")
	err = app.SaveProjectEnvConfig(proj.ID, env.ID, 9899, "/statement-query-service")
	if err != nil {
		t.Fatalf("failed to save project env config: %v", err)
	}

	// Verify overrides are correctly queried
	cfgs, err := app.GetProjectEnvConfigs(env.ID)
	if err != nil {
		t.Fatalf("failed to get project env configs: %v", err)
	}
	if len(cfgs) != 1 || cfgs[0].Port != 9899 || cfgs[0].BasePath != "/statement-query-service" {
		t.Fatalf("unexpected project env configs: %+v", cfgs)
	}

	// 4. Start a mock server on port 9899 (matching the override!)
	serverPort := 9899
	serverAddr := fmt.Sprintf("127.0.0.1:%d", serverPort)
	
	mux := http.NewServeMux()
	mux.HandleFunc("/statement-query-service/statements", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": true}`))
	})

	listener, err := net.Listen("tcp", serverAddr)
	if err != nil {
		t.Skipf("Port %d is occupied, skipping call execution test: %v", serverPort, err)
		return
	}
	
	httpServer := &http.Server{Handler: mux}
	go func() {
		_ = httpServer.Serve(listener)
	}()
	defer httpServer.Close()

	methods, _ := db.GetMethods(sqlDB, proj.ID)
	method := methods[0]

	// 5. Invoke the endpoint; it should use port 9899 and join base path prefix
	res, err := app.InvokeRESTful(method.ID, env.ID, "{}", "{}")
	if err != nil {
		t.Fatalf("InvokeRESTful failed: %v", err)
	}

	if !strings.Contains(res.GRPCStatus, "200") {
		t.Errorf("expected status 200, got %s, error message: %s", res.GRPCStatus, res.ErrorMessage)
	}
	if !strings.Contains(res.ResponseJSON, `"success": true`) {
		t.Errorf("expected success response, got %s", res.ResponseJSON)
	}
}

func setupBatchTestApp(t *testing.T) *App {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	sqlDB, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to initialize test DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	projectsDir := filepath.Join(tempDir, "projects")
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		t.Fatalf("failed to create projects dir: %v", err)
	}

	return &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: projectsDir,
	}
}

func TestBatchInvokeGRPC(t *testing.T) {
	app := setupBatchTestApp(t)

	protoContent := `
syntax = "proto3";
package greeter;

message HelloRequest {
  string name = 1;
}

message HelloReply {
  string message = 1;
}

service GreeterService {
  rpc SayHello (HelloRequest) returns (HelloReply);
}
`
	proj, err := app.ImportProtoProject("Batch gRPC Project", "greeter.proto", base64.StdEncoding.EncodeToString([]byte(protoContent)), "")
	if err != nil {
		t.Fatalf("failed to import proto project: %v", err)
	}
	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil || len(methods) != 1 {
		t.Fatalf("failed to load rpc methods: %v, count=%d", err, len(methods))
	}
	method := methods[0]

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer lis.Close()
	serverAddr := lis.Addr().(*net.TCPAddr)

	verID, srcFiles, err := app.loadProjectVersionProtoFiles(proj)
	if err != nil {
		t.Fatalf("failed to load proto files from DB: %v", err)
	}
	md, err := proto.GetMethodDescriptorFromFiles(verID, srcFiles, "greeter", "GreeterService", "SayHello")
	if err != nil {
		t.Fatalf("failed to parse proto: %v", err)
	}
	inputDesc := md.GetInputType()
	outputDesc := md.GetOutputType()

	grpcServer := grpc.NewServer()
	handler := func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
		reqRaw := &RawMessage{}
		if err := dec(reqRaw); err != nil {
			return nil, err
		}
		reqMsg := dynamic.NewMessage(inputDesc)
		if err := reqMsg.Unmarshal(reqRaw.Bytes); err != nil {
			return nil, err
		}
		name := reqMsg.GetFieldByName("name").(string)

		resMsg := dynamic.NewMessage(outputDesc)
		resMsg.SetFieldByName("message", "Echo: "+name)
		resBytes, err := resMsg.Marshal()
		if err != nil {
			return nil, err
		}
		return &RawMessage{Bytes: resBytes}, nil
	}
	grpcServer.RegisterService(&grpc.ServiceDesc{
		ServiceName: "greeter.GreeterService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{
			{MethodName: "SayHello", Handler: handler},
		},
		Streams:  []grpc.StreamDesc{},
		Metadata: "greeter.proto",
	}, struct{}{})

	go func() {
		_ = grpcServer.Serve(lis)
	}()
	defer grpcServer.Stop()

	env, err := app.SaveEnvironment(0, "Batch gRPC Env", serverAddr.IP.String(), serverAddr.Port, false, `{"tag":"v1"}`, 10)
	if err != nil {
		t.Fatalf("failed to save env: %v", err)
	}

	res, err := app.BatchInvoke(BatchInvokeRequest{
		MethodID:      method.ID,
		EnvironmentID: env.ID,
		RequestJSON:   `{"name": "{{tag}}-{{seq}}-{{uuid}}"}`,
		MetadataJSON:  `{"x-req-seq": "{{seq}}"}`,
		TotalRequests: 12,
		Concurrency:   4,
		DelayMS:       0,
		SaveHistory:   true,
	})
	if err != nil {
		t.Fatalf("BatchInvoke failed: %v", err)
	}

	if res.CompletedCount != 12 || res.SuccessCount != 12 || res.FailureCount != 0 || res.Cancelled {
		t.Fatalf("unexpected batch summary: %+v", res)
	}
	if res.StatusCounts["OK"] != 12 {
		t.Errorf("expected 12 OK status, got %+v", res.StatusCounts)
	}
	if res.MinMS > res.P50MS || res.P50MS > res.P95MS || res.P95MS > res.P99MS || res.P99MS > res.MaxMS {
		t.Errorf("invalid latency percentiles: min=%d p50=%d p95=%d p99=%d max=%d", res.MinMS, res.P50MS, res.P95MS, res.P99MS, res.MaxMS)
	}

	uuidSeen := make(map[string]bool)
	uuidRe := regexp.MustCompile(`v1-(\d+)-([0-9a-f\-]{36})`)
	for i, item := range res.Items {
		if item.Index != i+1 {
			t.Errorf("expected item index %d, got %d", i+1, item.Index)
		}
		if !item.Success || item.Status != "OK" {
			t.Errorf("expected item %d success, got status=%s err=%s", item.Index, item.Status, item.ErrorMessage)
		}
		matches := uuidRe.FindStringSubmatch(item.ResponseJSON)
		if len(matches) != 3 {
			t.Errorf("expected rendered seq & uuid in response, got: %s", item.ResponseJSON)
			continue
		}
		if matches[1] != strconv.Itoa(item.Index) {
			t.Errorf("expected seq %d in response, got %s", item.Index, matches[1])
		}
		if uuidSeen[matches[2]] {
			t.Errorf("duplicate uuid detected across batch requests: %s", matches[2])
		}
		uuidSeen[matches[2]] = true
	}

	histories, err := app.GetCallHistory(proj.ID, env.ID, "", 50)
	if err != nil {
		t.Fatalf("failed to get call history: %v", err)
	}
	// 批量调用应合并为 1 条批量历史记录，且内部包含完整的 12 条明细
	if len(histories) != 1 {
		t.Fatalf("expected 1 merged batch call history, got %d", len(histories))
	}
	h := histories[0]
	if !h.IsBatch || h.GRPCStatus != "OK" || h.BatchSummary == "" {
		t.Errorf("expected merged batch history metadata, got: is_batch=%v status=%q summary=%q", h.IsBatch, h.GRPCStatus, h.BatchSummary)
	}
	var restoredBatch BatchCallResult
	if err := json.Unmarshal([]byte(h.ResponseJSON), &restoredBatch); err != nil {
		t.Fatalf("failed to unmarshal merged batch response JSON: %v", err)
	}
	if restoredBatch.CompletedCount != 12 || restoredBatch.SuccessCount != 12 || len(restoredBatch.Items) != 12 {
		t.Errorf("unexpected restored batch result: completed=%d success=%d items=%d", restoredBatch.CompletedCount, restoredBatch.SuccessCount, len(restoredBatch.Items))
	}
}

func TestBatchInvokeRESTful(t *testing.T) {
	app := setupBatchTestApp(t)

	var inFlight atomic.Int64
	var maxInFlight atomic.Int64

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		time.Sleep(30 * time.Millisecond)

		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seqVal := 0
		if s, ok := body["seq"].(float64); ok {
			seqVal = int(s)
		}

		w.Header().Set("Content-Type", "application/json")
		if seqVal%2 == 0 {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"seq":%d}`, seqVal)))
		} else {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":false,"seq":%d}`, seqVal)))
		}
	}))
	defer server.Close()

	proj, err := app.ImportRestfulProject("Batch REST Project", "api.json", base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"info": { "title": "Batch REST" },
		"paths": {
			"/batch-test": {
				"post": { "summary": "Batch Test", "tags": ["test"] }
			}
		}
	}`)), "")
	if err != nil {
		t.Fatalf("failed to import restful project: %v", err)
	}
	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil || len(methods) != 1 {
		t.Fatalf("failed to load restful methods: %v", err)
	}

	addrParts := strings.Split(strings.TrimPrefix(server.URL, "http://"), ":")
	port, _ := strconv.Atoi(addrParts[1])
	env, err := app.SaveEnvironment(0, "Batch REST Env", addrParts[0], port, false, "{}", 10)
	if err != nil {
		t.Fatalf("failed to save env: %v", err)
	}

	res, err := app.BatchInvoke(BatchInvokeRequest{
		MethodID:      methods[0].ID,
		EnvironmentID: env.ID,
		RequestJSON:   `{"seq": {{seq}}}`,
		MetadataJSON:  `{}`,
		RequestType:   "json",
		TotalRequests: 10,
		Concurrency:   5,
		DelayMS:       0,
		SaveHistory:   false,
	})
	if err != nil {
		t.Fatalf("BatchInvoke RESTful failed: %v", err)
	}

	if res.CompletedCount != 10 || res.SuccessCount != 5 || res.FailureCount != 5 || res.Cancelled {
		t.Fatalf("unexpected REST batch summary: %+v", res)
	}
	if maxInFlight.Load() <= 1 {
		t.Errorf("expected concurrent in-flight requests > 1, got %d", maxInFlight.Load())
	}

	histories, err := app.GetCallHistory(proj.ID, env.ID, "", 50)
	if err != nil {
		t.Fatalf("failed to get call history: %v", err)
	}
	if len(histories) != 0 {
		t.Errorf("expected 0 histories when SaveHistory=false, got %d", len(histories))
	}
}

func TestBatchInvokeCancel(t *testing.T) {
	app := setupBatchTestApp(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(150 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer server.Close()

	proj, err := app.ImportRestfulProject("Cancel REST Project", "api.json", base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"info": { "title": "Cancel REST" },
		"paths": {
			"/slow": {
				"get": { "summary": "Slow Endpoint", "tags": ["test"] }
			}
		}
	}`)), "")
	if err != nil {
		t.Fatalf("failed to import restful project: %v", err)
	}
	methods, _ := app.GetRPCMethods(proj.ID)

	addrParts := strings.Split(strings.TrimPrefix(server.URL, "http://"), ":")
	port, _ := strconv.Atoi(addrParts[1])
	env, err := app.SaveEnvironment(0, "Cancel Env", addrParts[0], port, false, "{}", 10)
	if err != nil {
		t.Fatalf("failed to save env: %v", err)
	}

	type batchOut struct {
		res *BatchCallResult
		err error
	}
	ch := make(chan batchOut, 1)
	go func() {
		r, e := app.BatchInvoke(BatchInvokeRequest{
			MethodID:      methods[0].ID,
			EnvironmentID: env.ID,
			RequestJSON:   `{}`,
			MetadataJSON:  `{}`,
			TotalRequests: 20,
			Concurrency:   2,
			DelayMS:       0,
			SaveHistory:   false,
		})
		ch <- batchOut{res: r, err: e}
	}()

	time.Sleep(120 * time.Millisecond)
	cancelled := app.CancelBatchInvoke()
	if !cancelled {
		t.Fatalf("expected CancelBatchInvoke to return true while running")
	}

	out := <-ch
	if out.err != nil {
		t.Fatalf("expected nil error on cancelled batch invoke, got %v", out.err)
	}
	if !out.res.Cancelled {
		t.Errorf("expected res.Cancelled=true, got false")
	}
	if out.res.CompletedCount >= 20 {
		t.Errorf("expected CompletedCount < 20 after cancel, got %d", out.res.CompletedCount)
	}
}

func TestBatchInvokeValidation(t *testing.T) {
	app := setupBatchTestApp(t)

	invalidCases := []BatchInvokeRequest{
		{TotalRequests: 0, Concurrency: 1, DelayMS: 0},
		{TotalRequests: 1001, Concurrency: 1, DelayMS: 0},
		{TotalRequests: 10, Concurrency: 0, DelayMS: 0},
		{TotalRequests: 10, Concurrency: 201, DelayMS: 0},
		{TotalRequests: 10, Concurrency: 2, DelayMS: -1},
	}

	for i, tc := range invalidCases {
		if _, err := app.BatchInvoke(tc); err == nil {
			t.Errorf("case %d: expected validation error for %+v, got nil", i, tc)
		}
	}
}

func TestProjectMultiVersionLifecycle(t *testing.T) {
	app := setupBatchTestApp(t)

	v1Proto := `
syntax = "proto3";
package billing;
message CreateReq { string order_id = 1; }
message CreateRsp { int32 code = 1; }
message CancelReq { string order_id = 1; }
message CancelRsp { int32 code = 1; }
service BillingService {
  rpc CreateOrder (CreateReq) returns (CreateRsp);
  rpc CancelOrder (CancelReq) returns (CancelRsp);
}
`
	// 1. 导入时不传版本号，默认生成当前毫秒时间戳
	projV1, err := app.ImportProtoProject("Billing", "billing_v1.proto", base64.StdEncoding.EncodeToString([]byte(v1Proto)), "")
	if err != nil {
		t.Fatalf("ImportProtoProject v1 failed: %v", err)
	}
	if _, err := strconv.ParseInt(projV1.CurrentVersion, 10, 64); err != nil {
		t.Fatalf("expected numeric ms version, got %q", projV1.CurrentVersion)
	}
	v1ID := projV1.CurrentVersionID

	methodsV1, err := app.GetRPCMethods(projV1.ID)
	if err != nil || len(methodsV1) != 2 {
		t.Fatalf("expected 2 methods in v1, got %d (err=%v)", len(methodsV1), err)
	}
	var cancelID int64
	for _, m := range methodsV1 {
		if m.MethodName == "CancelOrder" {
			cancelID = m.ID
		}
	}
	if _, err := app.SaveExample(0, cancelID, "Cancel Default", `{"orderId":"123"}`, "{}", "", ""); err != nil {
		t.Fatalf("SaveExample failed: %v", err)
	}

	// 2. 更新时指定自定义版本号 v2.0.0（移除 CancelOrder，新增 QueryOrder）
	v2Proto := `
syntax = "proto3";
package billing;
message CreateReq { string order_id = 1; }
message CreateRsp { int32 code = 1; }
message QueryReq { string order_id = 1; }
message QueryRsp { string status = 1; }
service BillingService {
  rpc CreateOrder (CreateReq) returns (CreateRsp);
  rpc QueryOrder (QueryReq) returns (QueryRsp);
}
`
	projV2, err := app.UpdateProtoProject(projV1.ID, "billing_v2.proto", base64.StdEncoding.EncodeToString([]byte(v2Proto)), "v2.0.0")
	if err != nil {
		t.Fatalf("UpdateProtoProject v2 failed: %v", err)
	}
	if projV2.CurrentVersion != "v2.0.0" {
		t.Fatalf("expected current version v2.0.0, got %q", projV2.CurrentVersion)
	}
	v2ID := projV2.CurrentVersionID

	// 校验 v2 下模板生成正常且只有 2 个方法
	methodsV2, err := app.GetRPCMethods(projV1.ID)
	if err != nil || len(methodsV2) != 2 {
		t.Fatalf("expected 2 methods in v2, got %d", len(methodsV2))
	}
	var queryID int64
	for _, m := range methodsV2 {
		if m.MethodName == "QueryOrder" {
			queryID = m.ID
		}
	}
	tpl, err := app.GenerateRequestTemplate(queryID)
	if err != nil || !strings.Contains(tpl, "orderId") {
		t.Fatalf("GenerateRequestTemplate in v2 failed: tpl=%s err=%v", tpl, err)
	}

	// 3. 修改版本号与重名校验
	if _, err := app.RenameProjectVersion(projV1.ID, v2ID, projV1.CurrentVersion); err == nil {
		t.Fatalf("expected duplicate version rename error")
	}
	renamed, err := app.RenameProjectVersion(projV1.ID, v2ID, "v2.0.1-custom")
	if err != nil || renamed.Version != "v2.0.1-custom" {
		t.Fatalf("RenameProjectVersion failed: %+v err=%v", renamed, err)
	}

	// 4. 切换回 v1，验证 CancelOrder 及其预设样例完整恢复
	switched, err := app.SwitchProjectVersion(projV1.ID, v1ID)
	if err != nil || switched.CurrentVersionID != v1ID {
		t.Fatalf("SwitchProjectVersion back to v1 failed: %v", err)
	}
	examplesBack, err := app.GetProjectExamples(projV1.ID)
	if err != nil || len(examplesBack) != 1 || examplesBack[0].Name != "Cancel Default" {
		t.Fatalf("expected CancelOrder example restored after switching back to v1, got %+v (err=%v)", examplesBack, err)
	}

	// 5. 拒绝删除当前激活版本 v1ID，允许删除非当前版本 v2ID
	if err := app.DeleteProjectVersion(projV1.ID, v1ID); err == nil {
		t.Fatalf("expected error deleting active version")
	}
	if err := app.DeleteProjectVersion(projV1.ID, v2ID); err != nil {
		t.Fatalf("DeleteProjectVersion non-current failed: %v", err)
	}

	versions, err := app.GetProjectVersions(projV1.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("expected 1 remaining version, got %d (err=%v)", len(versions), err)
	}
}

func TestRestfulMultiVersionLifecycle(t *testing.T) {
	app := setupBatchTestApp(t)

	specV1 := base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"paths": {
			"/orders": { "get": { "summary": "List Orders" } }
		}
	}`))
	specV2 := base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"paths": {
			"/orders": { "get": { "summary": "List Orders" } },
			"/orders/{id}": { "delete": { "summary": "Delete Order" } }
		}
	}`))

	p1, err := app.ImportRestfulProject("OrderREST", "openapi_v1.json", specV1, "r1")
	if err != nil || p1.CurrentVersion != "r1" {
		t.Fatalf("ImportRestfulProject failed: %v", err)
	}
	p2, err := app.UpdateRestfulProject(p1.ID, "openapi_v2.json", specV2, "")
	if err != nil {
		t.Fatalf("UpdateRestfulProject failed: %v", err)
	}
	if _, err := strconv.ParseInt(p2.CurrentVersion, 10, 64); err != nil {
		t.Fatalf("expected ms version on restful update, got %q", p2.CurrentVersion)
	}

	methodsV2, _ := app.GetRPCMethods(p1.ID)
	if len(methodsV2) != 2 {
		t.Fatalf("expected 2 restful methods in v2, got %d", len(methodsV2))
	}

	// 切回 r1 并导出 ZIP
	if _, err := app.SwitchProjectVersion(p1.ID, p1.CurrentVersionID); err != nil {
		t.Fatalf("SwitchProjectVersion failed: %v", err)
	}
	methodsV1, _ := app.GetRPCMethods(p1.ID)
	if len(methodsV1) != 1 {
		t.Fatalf("expected 1 restful method after switching back to r1, got %d", len(methodsV1))
	}
	zipB64, err := app.ExportProjectVersionZip(p1.ID, p2.CurrentVersionID)
	if err != nil || zipB64 == "" {
		t.Fatalf("ExportProjectVersionZip for restful failed: %v", err)
	}
}

func TestMigrateLegacyProjectsToDB(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "grpc-legacy-migrate-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sqlDB, err := db.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer sqlDB.Close()

	// 构造旧版磁盘目录项目
	legacyDiskDir := filepath.Join(tempDir, "projects", "LegacySvc_123456")
	if err := os.MkdirAll(legacyDiskDir, 0755); err != nil {
		t.Fatalf("failed to create legacy disk dir: %v", err)
	}
	legacyProto := `
syntax = "proto3";
package legacy;
message PingReq { string ping = 1; }
message PingRsp { string pong = 1; }
service LegacyService {
  rpc Ping (PingReq) returns (PingRsp);
}
`
	if err := os.WriteFile(filepath.Join(legacyDiskDir, "legacy.proto"), []byte(legacyProto), 0644); err != nil {
		t.Fatalf("failed to write legacy proto: %v", err)
	}

	res, err := sqlDB.Exec(`INSERT INTO proto_projects (name, source_type, root_path, project_type, current_version_id) 
		VALUES ('LegacySvc', 'single', ?, 'grpc', 0)`, filepath.ToSlash(legacyDiskDir))
	if err != nil {
		t.Fatalf("failed to insert legacy project: %v", err)
	}
	projID, _ := res.LastInsertId()
	if _, err := sqlDB.Exec(`INSERT INTO rpc_methods (project_id, package_name, service_name, method_name, request_type, response_type, client_streaming, server_streaming)
		VALUES (?, 'legacy', 'LegacyService', 'Ping', 'legacy.PingReq', 'legacy.PingRsp', 0, 0)`, projID); err != nil {
		t.Fatalf("failed to insert legacy method: %v", err)
	}

	app := &App{
		ctx:         context.Background(),
		sqlDB:       sqlDB,
		projectsDir: filepath.Join(tempDir, "projects"),
	}
	app.migrateLegacyProjectsToDB()

	migratedProj, err := db.GetProject(sqlDB, projID)
	if err != nil {
		t.Fatalf("GetProject after migration failed: %v", err)
	}
	if migratedProj.CurrentVersionID <= 0 || migratedProj.RootPath != "" {
		t.Fatalf("expected project migrated with version id > 0 and empty RootPath, got: %+v", migratedProj)
	}
	if _, statErr := os.Stat(legacyDiskDir); !os.IsNotExist(statErr) {
		t.Errorf("expected legacy disk directory to be cleaned up after migration: %s", legacyDiskDir)
	}

	methods, err := app.GetRPCMethods(projID)
	if err != nil || len(methods) != 1 {
		t.Fatalf("expected 1 method after migration, got %d (err=%v)", len(methods), err)
	}
	tpl, err := app.GenerateRequestTemplate(methods[0].ID)
	if err != nil || !strings.Contains(tpl, "ping") {
		t.Fatalf("GenerateRequestTemplate after migration failed: tpl=%s err=%v", tpl, err)
	}
	if zipB64, err := app.ExportProtoProjectZip(projID); err != nil || zipB64 == "" {
		t.Fatalf("ExportProtoProjectZip after migration failed: %v", err)
	}
}

func TestSaveBatchResultInExampleAndExportImport(t *testing.T) {
	app := setupBatchTestApp(t)

	protoSrc := `
syntax = "proto3";
package demo;
message EchoReq { string msg = 1; }
message EchoRsp { string msg = 1; }
service EchoService {
  rpc Echo (EchoReq) returns (EchoRsp);
}
`
	b64 := base64.StdEncoding.EncodeToString([]byte(protoSrc))
	proj, err := app.ImportProtoProject("EchoDemo", "echo.proto", b64, "v1")
	if err != nil {
		t.Fatalf("ImportProtoProject failed: %v", err)
	}
	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil || len(methods) != 1 {
		t.Fatalf("GetRPCMethods failed: %v", err)
	}

	batchSnap := BatchCallResult{
		TotalRequests:  3,
		CompletedCount: 3,
		SuccessCount:   3,
		QPS:            150.5,
		TotalElapsedMS: 20,
		Items: []BatchCallItem{
			{Index: 1, Status: "OK", Success: true, ElapsedMS: 6, RequestJSON: `{"msg":"1"}`, ResponseJSON: `{"msg":"1"}`},
			{Index: 2, Status: "OK", Success: true, ElapsedMS: 7, RequestJSON: `{"msg":"2"}`, ResponseJSON: `{"msg":"2"}`},
			{Index: 3, Status: "OK", Success: true, ElapsedMS: 7, RequestJSON: `{"msg":"3"}`, ResponseJSON: `{"msg":"3"}`},
		},
	}
	batchBytes, _ := json.Marshal(batchSnap)

	saved, err := app.SaveExample(0, methods[0].ID, "Batch Preset", `{"msg":"{{seq}}"}`, `{}`, "", string(batchBytes))
	if err != nil {
		t.Fatalf("SaveExample with batch result failed: %v", err)
	}
	if saved.BatchResultJSON != string(batchBytes) {
		t.Errorf("expected saved BatchResultJSON to match")
	}

	// 验证读取与导出导入完整保留 batch_result_json
	exportedJSON, err := app.ExportProjectExamples(proj.ID)
	if err != nil {
		t.Fatalf("ExportProjectExamples failed: %v", err)
	}
	if !strings.Contains(exportedJSON, "batch_result_json") {
		t.Errorf("expected exported JSON to contain batch_result_json")
	}

	proj2, err := app.ImportProtoProject("EchoDemoCopy", "echo.proto", b64, "v1")
	if err != nil {
		t.Fatalf("ImportProtoProject copy failed: %v", err)
	}
	count, err := app.ImportProjectExamples(proj2.ID, exportedJSON)
	if err != nil || count != 1 {
		t.Fatalf("ImportProjectExamples failed: count=%d err=%v", count, err)
	}
	copiedExamples, err := app.GetProjectExamples(proj2.ID)
	if err != nil || len(copiedExamples) != 1 || copiedExamples[0].BatchResultJSON != string(batchBytes) {
		t.Fatalf("expected BatchResultJSON preserved after export/import, got: %+v (err=%v)", copiedExamples, err)
	}
}

func TestEnvMetadataInheritedAndOverriddenInRequests(t *testing.T) {
	app := setupBatchTestApp(t)

	// 1. 验证 RESTful 请求自动继承环境头，且单次请求头可大小写不敏感覆盖环境头
	var capturedOpIDs []string
	var capturedSourceApp string
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedOpIDs = r.Header.Values("X-Operator-Id")
		capturedSourceApp = r.Header.Get("x-source-app")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer httpSrv.Close()

	addrParts := strings.Split(strings.TrimPrefix(httpSrv.URL, "http://"), ":")
	httpPort, _ := strconv.Atoi(addrParts[1])
	env, err := app.SaveEnvironment(0, "Inherited Env", addrParts[0], httpPort, false,
		`{"x-operator-id":"34","x-source-app":"test proto grpc"}`, 10)
	if err != nil {
		t.Fatalf("SaveEnvironment failed: %v", err)
	}

	restProj, err := app.ImportRestfulProject("HeaderTestREST", "api.json", base64.StdEncoding.EncodeToString([]byte(`{
		"openapi": "3.0.0",
		"paths": { "/api/rent/bills/page": { "post": { "summary": "Page Bills" } } }
	}`)), "v1")
	if err != nil {
		t.Fatalf("ImportRestfulProject failed: %v", err)
	}
	restMethods, _ := app.GetRPCMethods(restProj.ID)

	// 1a. 单次不传任何头 -> 应自动发送环境中的 x-operator-id 与 x-source-app
	h1, err := app.InvokeRESTful(restMethods[0].ID, env.ID, `{}`, `{}`)
	if err != nil || !strings.HasPrefix(h1.GRPCStatus, "200") {
		t.Fatalf("InvokeRESTful failed: %v (status=%v)", err, h1)
	}
	if len(capturedOpIDs) != 1 || capturedOpIDs[0] != "34" || capturedSourceApp != "test proto grpc" {
		t.Fatalf("expected inherited headers, got opIDs=%v sourceApp=%q", capturedOpIDs, capturedSourceApp)
	}

	// 1b. 单次传入大小写不同的 X-Operator-Id -> 应覆盖环境值且不重复发送
	_, err = app.InvokeRESTful(restMethods[0].ID, env.ID, `{}`, `{"X-Operator-Id":"99"}`)
	if err != nil {
		t.Fatalf("InvokeRESTful override failed: %v", err)
	}
	if len(capturedOpIDs) != 1 || capturedOpIDs[0] != "99" || capturedSourceApp != "test proto grpc" {
		t.Fatalf("expected overridden header without duplicates, got opIDs=%v sourceApp=%q", capturedOpIDs, capturedSourceApp)
	}

	// 2. 验证 gRPC 单次与批量调用同样继承并支持覆盖环境 metadata
	protoSrc := `
syntax = "proto3";
package hdr;
message PingReq { string msg = 1; }
message PingRsp { string op = 1; string app = 2; }
service HdrService {
  rpc Ping (PingReq) returns (PingRsp);
}
`
	grpcProj, err := app.ImportProtoProject("HeaderTestGRPC", "hdr.proto", base64.StdEncoding.EncodeToString([]byte(protoSrc)), "v1")
	if err != nil {
		t.Fatalf("ImportProtoProject failed: %v", err)
	}
	grpcMethods, _ := app.GetRPCMethods(grpcProj.ID)
	verID, files, err := app.loadProjectVersionProtoFiles(grpcProj)
	if err != nil {
		t.Fatalf("loadProjectVersionProtoFiles failed: %v", err)
	}
	md, err := proto.GetMethodDescriptorFromFiles(verID, files, "hdr", "HdrService", "Ping")
	if err != nil {
		t.Fatalf("GetMethodDescriptorFromFiles failed: %v", err)
	}
	inDesc, outDesc := md.GetInputType(), md.GetOutputType()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	defer lis.Close()
	grpcAddr := lis.Addr().(*net.TCPAddr)

	grpcServer := grpc.NewServer()
	handler := func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
		raw := &RawMessage{}
		if err := dec(raw); err != nil {
			return nil, err
		}
		reqMsg := dynamic.NewMessage(inDesc)
		if err := reqMsg.Unmarshal(raw.Bytes); err != nil {
			return nil, err
		}
		incoming, _ := grpcmetadata.FromIncomingContext(ctx)
		opVal := ""
		if vals := incoming.Get("x-operator-id"); len(vals) > 0 {
			opVal = vals[0]
		}
		appVal := ""
		if vals := incoming.Get("x-source-app"); len(vals) > 0 {
			appVal = vals[0]
		}
		rspMsg := dynamic.NewMessage(outDesc)
		rspMsg.SetFieldByName("op", opVal)
		rspMsg.SetFieldByName("app", appVal)
		resBytes, err := rspMsg.Marshal()
		if err != nil {
			return nil, err
		}
		return &RawMessage{Bytes: resBytes}, nil
	}
	grpcServer.RegisterService(&grpc.ServiceDesc{
		ServiceName: "hdr.HdrService",
		HandlerType: (*interface{})(nil),
		Methods:     []grpc.MethodDesc{{MethodName: "Ping", Handler: handler}},
		Metadata:    "hdr.proto",
	}, struct{}{})
	go func() { _ = grpcServer.Serve(lis) }()
	defer grpcServer.Stop()

	grpcEnv, err := app.SaveEnvironment(0, "Inherited gRPC Env", grpcAddr.IP.String(), grpcAddr.Port, false,
		`{"x-operator-id":"34","x-source-app":"test proto grpc"}`, 10)
	if err != nil {
		t.Fatalf("SaveEnvironment gRPC failed: %v", err)
	}

	gRes, err := app.InvokeGRPC(grpcMethods[0].ID, grpcEnv.ID, `{"msg":"hi"}`, `{}`)
	if err != nil || gRes.GRPCStatus != "OK" {
		t.Fatalf("InvokeGRPC failed: %v (res=%+v)", err, gRes)
	}
	if !strings.Contains(gRes.ResponseJSON, `"op": "34"`) || !strings.Contains(gRes.ResponseJSON, `"app": "test proto grpc"`) {
		t.Fatalf("expected gRPC server to receive inherited metadata, got: %s", gRes.ResponseJSON)
	}

	bRes, err := app.BatchInvoke(BatchInvokeRequest{
		MethodID:      grpcMethods[0].ID,
		EnvironmentID: grpcEnv.ID,
		RequestJSON:   `{"msg":"hi"}`,
		MetadataJSON:  `{"x-operator-id":"88"}`,
		TotalRequests: 2,
		Concurrency:   2,
	})
	if err != nil || bRes.SuccessCount != 2 {
		t.Fatalf("BatchInvoke failed: %v (res=%+v)", err, bRes)
	}
	for _, item := range bRes.Items {
		if !strings.Contains(item.ResponseJSON, `"op": "88"`) || !strings.Contains(item.ResponseJSON, `"app": "test proto grpc"`) {
			t.Fatalf("expected batch gRPC to inherit & override metadata, got: %s", item.ResponseJSON)
		}
	}
}

func TestSOAPProjectEndToEnd(t *testing.T) {
	app := setupBatchTestApp(t)

	// 1. 启动模拟 SOAP 服务端（同时处理 WSDL ?wsdl/?xsd=1 与 SOAP 1.1/1.2 调用）
	extXSD := `<?xml version="1.0" encoding="UTF-8"?>
<xsd:schema xmlns:xsd="http://www.w3.org/2001/XMLSchema" targetNamespace="http://example.com/e2e">
  <xsd:element name="EchoReq">
    <xsd:complexType>
      <xsd:sequence>
        <xsd:element name="text" type="xsd:string"/>
      </xsd:sequence>
    </xsd:complexType>
  </xsd:element>
</xsd:schema>`

	wsdlV1 := `<?xml version="1.0" encoding="UTF-8"?>
<wsdl:definitions xmlns:wsdl="http://schemas.xmlsoap.org/wsdl/"
                  xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/"
                  xmlns:soap12="http://schemas.xmlsoap.org/wsdl/soap12/"
                  xmlns:tns="http://example.com/e2e"
                  xmlns:xsd="http://www.w3.org/2001/XMLSchema"
                  targetNamespace="http://example.com/e2e">
  <wsdl:types>
    <xsd:schema targetNamespace="http://example.com/e2e">
      <xsd:import namespace="http://example.com/e2e" schemaLocation="/ws/echo?xsd=1"/>
    </xsd:schema>
  </wsdl:types>
  <wsdl:message name="EchoInput">
    <wsdl:part name="parameters" element="tns:EchoReq"/>
  </wsdl:message>
  <wsdl:portType name="EchoPortType">
    <wsdl:operation name="Echo">
      <wsdl:input message="tns:EchoInput"/>
    </wsdl:operation>
  </wsdl:portType>
  <wsdl:binding name="EchoSoap11" type="tns:EchoPortType">
    <soap:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="Echo">
      <soap:operation soapAction="urn:Echo11"/>
      <wsdl:input><soap:body use="literal"/></wsdl:input>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:binding name="EchoSoap12" type="tns:EchoPortType">
    <soap12:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="Echo">
      <soap12:operation soapAction="urn:Echo12"/>
      <wsdl:input><soap12:body use="literal"/></wsdl:input>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:service name="EchoSOAPService">
    <wsdl:port name="EchoPort11" binding="tns:EchoSoap11">
      <soap:address location="http://127.0.0.1/ws/echo11"/>
    </wsdl:port>
    <wsdl:port name="EchoPort12" binding="tns:EchoSoap12">
      <soap12:address location="http://127.0.0.1/ws/echo12"/>
    </wsdl:port>
  </wsdl:service>
</wsdl:definitions>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/xml; charset=utf-8")
			if r.URL.Query().Get("xsd") == "1" {
				_, _ = w.Write([]byte(extXSD))
				return
			}
			_, _ = w.Write([]byte(wsdlV1))
			return
		}
		ct := r.Header.Get("Content-Type")
		sa := r.Header.Get("SOAPAction")
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		_, _ = w.Write([]byte(fmt.Sprintf(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><EchoResponse><ct>%s</ct><sa>%s</sa></EchoResponse></soap:Body></soap:Envelope>`, ct, sa)))
	}))
	defer srv.Close()

	// 2. 通过 URL 导入 WSDL（含外部 XSD）
	proj, err := app.ImportProjectFromURL("EchoSOAP", srv.URL+"/ws/echo?wsdl", "soap", "v1")
	if err != nil {
		t.Fatalf("ImportProjectFromURL soap failed: %v", err)
	}
	if proj.ProjectType != "soap" || proj.CurrentVersion != "v1" {
		t.Fatalf("unexpected imported soap project: %+v", proj)
	}

	methods, err := app.GetRPCMethods(proj.ID)
	if err != nil || len(methods) != 2 {
		t.Fatalf("expected 2 soap methods (1.1 & 1.2), got %d (err=%v)", len(methods), err)
	}

	// 验证模板生成
	tpl, err := app.GenerateRequestTemplate(methods[0].ID)
	if err != nil || !strings.Contains(tpl, "<text>string</text>") {
		t.Fatalf("GenerateRequestTemplate for soap failed: tpl=%s err=%v", tpl, err)
	}

	// 3. 验证单次 SOAP 1.1 与 SOAP 1.2 调用
	env, err := app.SaveEnvironment(0, "SOAP Test Env", srv.URL, 0, false, `{"X-Env-Var":"soap-ok"}`, 10)
	if err != nil {
		t.Fatalf("SaveEnvironment failed: %v", err)
	}

	var m11, m12 db.RPCMethod
	for _, m := range methods {
		if m.RequestType == "soap11" {
			m11 = m
		} else {
			m12 = m
		}
	}

	h11, err := app.InvokeSOAP(m11.ID, env.ID, tpl, `{}`, "", "")
	if err != nil || !strings.HasPrefix(h11.GRPCStatus, "200") {
		t.Fatalf("InvokeSOAP 1.1 failed: err=%v hist=%+v", err, h11)
	}
	if !strings.Contains(h11.ResponseJSON, "urn:Echo11") {
		t.Fatalf("expected SOAPAction urn:Echo11 echoed in response, got:\n%s", h11.ResponseJSON)
	}

	h12, err := app.InvokeSOAP(m12.ID, env.ID, tpl, `{}`, "", "")
	if err != nil || !strings.HasPrefix(h12.GRPCStatus, "200") {
		t.Fatalf("InvokeSOAP 1.2 failed: err=%v hist=%+v", err, h12)
	}
	if !strings.Contains(h12.ResponseJSON, "application/soap+xml") || !strings.Contains(h12.ResponseJSON, "urn:Echo12") {
		t.Fatalf("expected SOAP 1.2 Content-Type with action in response, got:\n%s", h12.ResponseJSON)
	}

	// 4. 验证 SOAP 批量并发调用
	bRes, err := app.BatchInvoke(BatchInvokeRequest{
		MethodID:      m11.ID,
		EnvironmentID: env.ID,
		RequestJSON:   tpl,
		MetadataJSON:  `{}`,
		SOAPVersion:   "soap11",
		SOAPAction:    "urn:BatchAction",
		TotalRequests: 3,
		Concurrency:   2,
	})
	if err != nil || bRes.SuccessCount != 3 {
		t.Fatalf("BatchInvoke soap failed: err=%v res=%+v", err, bRes)
	}
	if !strings.Contains(bRes.Items[0].ResponseJSON, "urn:BatchAction") {
		t.Fatalf("expected overridden SOAPAction in batch response, got:\n%s", bRes.Items[0].ResponseJSON)
	}

	// 5. 验证更新为 Apifox JSON（含 cases 用例）、切换回 v1 与 ZIP 导出
	apifoxPayload := base64.StdEncoding.EncodeToString([]byte(`{
		"apifoxProject": "1.0.0",
		"info": { "name": "echo-soap" },
		"apiCollection": [{
			"name": "根目录",
			"items": [{
				"name": "EchoFromApifox",
				"api": {
					"method": "post",
					"path": "/ws/apifox",
					"requestBody": {
						"type": "application/xml",
						"examples": [{ "value": "<soap:Envelope xmlns:soap=\"http://schemas.xmlsoap.org/soap/envelope/\"><soap:Body><EchoFromApifox/></soap:Body></soap:Envelope>" }]
					},
					"cases": [{
						"name": "默认样例",
						"parameters": {
							"header": [{ "name": "X-Case-Header", "value": "case-val", "enable": true, "isDelete": false }]
						},
						"requestBody": {
							"data": "<soap:Envelope xmlns:soap=\"http://schemas.xmlsoap.org/soap/envelope/\"><soap:Body><EchoFromApifox><id>99</id></EchoFromApifox></soap:Body></soap:Envelope>"
						}
					}]
				}
			}]
		}]
	}`))
	p2, err := app.UpdateSOAPProject(proj.ID, "soap.apifox.json", apifoxPayload, "v2")
	if err != nil || p2.CurrentVersion != "v2" {
		t.Fatalf("UpdateSOAPProject failed: %v", err)
	}
	examplesV2, err := app.GetProjectExamples(proj.ID)
	if err != nil || len(examplesV2) != 1 || examplesV2[0].Name != "默认样例" || !strings.Contains(examplesV2[0].RequestJSON, "<id>99</id>") {
		t.Fatalf("expected 1 persisted apifox example after UpdateSOAPProject, got %+v (err=%v)", examplesV2, err)
	}
	if _, err := app.SwitchProjectVersion(proj.ID, proj.CurrentVersionID); err != nil {
		t.Fatalf("SwitchProjectVersion back to v1 failed: %v", err)
	}
	zipB64, err := app.ExportProjectVersionZip(proj.ID, proj.CurrentVersionID)
	if err != nil || zipB64 == "" {
		t.Fatalf("ExportProjectVersionZip for soap failed: %v", err)
	}
}




