package proto

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateRequestTemplateWithImportFromSubdir(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "proto-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	subDir := filepath.Join(tempDir, "sub")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("failed to create sub dir: %v", err)
	}

	modelsProto := `
syntax = "proto3";
package com.ailk.openbilling.service.imsinner;

message UserItem {
  string user_id = 1;
  int64 status = 2;
}

message UserLifecycleReq {
  string acct_id = 1;
  repeated string flags = 2;
  repeated UserItem items = 3;
}

message UserLifecycleRsp {
  int32 code = 1;
}
`

	serviceProto := `
syntax = "proto3";
package com.ailk.openbilling.service.imsinner;

import "models.proto";

service IImsInnerQueryService {
  rpc do_queryUserLifeCycleInfo (UserLifecycleReq) returns (UserLifecycleRsp);
}
`

	if err := os.WriteFile(filepath.Join(subDir, "models.proto"), []byte(modelsProto), 0644); err != nil {
		t.Fatalf("failed to write models.proto: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "service.proto"), []byte(serviceProto), 0644); err != nil {
		t.Fatalf("failed to write service.proto: %v", err)
	}

	template, err := GenerateRequestTemplate(tempDir, "COM.AILK.OPENBILLING.SERVICE.IMSINNER", "IImsInnerQueryService", "do_queryUserLifeCycleInfo")
	if err != nil {
		t.Fatalf("GenerateRequestTemplate failed: %v", err)
	}

	t.Logf("Generated JSON Template:\n%s", template)

	if !strings.Contains(template, "acctId") {
		t.Errorf("expected template to contain 'acctId', got: %s", template)
	}
	if !strings.Contains(template, "userId") {
		t.Errorf("expected template to contain 'userId', got: %s", template)
	}
	if !strings.Contains(template, "flags") {
		t.Errorf("expected template to contain 'flags', got: %s", template)
	}
}

func TestParseAndGenerateTemplateFromMemoryWithSubdirImport(t *testing.T) {
	files := []ProtoSourceFile{
		{
			RelativePath: "sub/models.proto",
			Content: `
syntax = "proto3";
package demo.user;
import "google/protobuf/timestamp.proto";

message UserItem {
  string user_id = 1;
  google.protobuf.Timestamp created_at = 2;
}
`,
			ContentHash: "h1",
			HasService:  false,
		},
		{
			RelativePath: "sub/service.proto",
			Content: `
syntax = "proto3";
package demo.user;
import "models.proto";

message GetUserReq {
  string id = 1;
  UserItem item = 2;
}
message GetUserRsp {
  int32 code = 1;
}

service UserService {
  rpc GetUser (GetUserReq) returns (GetUserRsp);
}
`,
			ContentHash: "h2",
			HasService:  true,
		},
	}

	_, methods, err := ParseProtoFilesFromMemory(files)
	if err != nil {
		t.Fatalf("ParseProtoFilesFromMemory failed: %v", err)
	}
	if len(methods) != 1 || methods[0].MethodName != "GetUser" {
		t.Fatalf("unexpected methods: %+v", methods)
	}

	// 验证基于 versionID 的缓存生成模板以及缓存失效
	tpl, err := GenerateRequestTemplateFromFiles(9991, files, "demo.user", "UserService", "GetUser")
	if err != nil {
		t.Fatalf("GenerateRequestTemplateFromFiles failed: %v", err)
	}
	if !strings.Contains(tpl, "userId") || !strings.Contains(tpl, "createdAt") {
		t.Errorf("expected template to contain 'userId' and 'createdAt', got: %s", tpl)
	}

	// 二次调用相同 versionID 与文件集合应命中缓存
	tplCached, err := GenerateRequestTemplateFromFiles(9991, files, "demo.user", "UserService", "GetUser")
	if err != nil || tplCached != tpl {
		t.Fatalf("expected cached descriptor hit, err=%v", err)
	}

	InvalidateVersionCache(9991)
	if _, err := GenerateRequestTemplateFromFiles(9991, nil, "demo.user", "UserService", "GetUser"); err == nil {
		t.Fatalf("expected error when files slice is nil")
	}
}

func TestExtractProtoFilesFromUploadZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	w1, _ := zw.Create("common/types.proto")
	_, _ = w1.Write([]byte(`syntax = "proto3"; package demo; message EchoReq { string msg = 1; }`))

	w2, _ := zw.Create("api/echo.proto")
	_, _ = w2.Write([]byte(`syntax = "proto3"; package demo; import "common/types.proto"; message EchoRsp { string msg = 1; } service EchoSvc { rpc Echo(EchoReq) returns (EchoRsp); }`))

	w3, _ := zw.Create("_request_examples.json")
	_, _ = w3.Write([]byte(`[{"package_name":"demo","service_name":"EchoSvc","method_name":"Echo","name":"ex1","request_json":"{}"}]`))
	_ = zw.Close()

	srcType, files, examplesJSON, err := ExtractProtoFilesFromUpload("bundle.zip", buf.Bytes())
	if err != nil {
		t.Fatalf("ExtractProtoFilesFromUpload failed: %v", err)
	}
	if srcType != "zip" {
		t.Errorf("expected sourceType zip, got %s", srcType)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 proto files, got %d", len(files))
	}
	if !strings.Contains(examplesJSON, "ex1") {
		t.Errorf("expected examplesJSON to be extracted, got %s", examplesJSON)
	}
	if _, methods, err := ParseProtoFilesFromMemory(files); err != nil || len(methods) != 1 {
		t.Fatalf("ParseProtoFilesFromMemory after zip extraction failed: methods=%d err=%v", len(methods), err)
	}
}
