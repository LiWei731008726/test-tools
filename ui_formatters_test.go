package main

import (
	"testing"

	"grpc-workbench/internal/db"
)

func TestFormatJSONAndXMLPretty(t *testing.T) {
	prettyJSON, err := formatJSONPretty(`{"a":1,"b":{"c":"ok"}}`)
	if err != nil {
		t.Fatalf("formatJSONPretty failed: %v", err)
	}
	wantJSON := "{\n  \"a\": 1,\n  \"b\": {\n    \"c\": \"ok\"\n  }\n}"
	if prettyJSON != wantJSON {
		t.Fatalf("unexpected pretty JSON:\ngot:\n%s\nwant:\n%s", prettyJSON, wantJSON)
	}

	if _, err := formatJSONPretty(`{invalid`); err == nil {
		t.Fatalf("expected error for invalid JSON")
	}

	prettyXML, err := formatXMLPretty(`<root><item id="1">hello</item></root>`)
	if err != nil {
		t.Fatalf("formatXMLPretty failed: %v", err)
	}
	wantXML := "<root>\n  <item id=\"1\">hello</item>\n</root>"
	if prettyXML != wantXML {
		t.Fatalf("unexpected pretty XML:\ngot:\n%s\nwant:\n%s", prettyXML, wantXML)
	}
}

func TestParseFileResponseInfo(t *testing.T) {
	if got := parseFileResponseInfo(`{"ok":true}`); got != nil {
		t.Fatalf("expected nil for normal JSON, got %+v", got)
	}
	raw := `{"type":"file_download","file_name":"report.pdf","file_size":2048,"content_type":"application/pdf","file_data_b64":"AQID"}`
	info := parseFileResponseInfo(raw)
	if info == nil || info.FileName != "report.pdf" || info.FileSize != 2048 {
		t.Fatalf("unexpected file response info: %+v", info)
	}
}

func TestMetadataHelpersAndTargetEndpoint(t *testing.T) {
	envPairs := parseEnvMetadataPairs(`{"Authorization":"Bearer 1","X-Env":"dev"}`)
	items := []MetadataItem{
		{Key: "authorization", Value: "Bearer 2", Enabled: true},
		{Key: "X-Trace", Value: "123", Enabled: true},
		{Key: "X-Disabled", Value: "skip", Enabled: false},
	}
	if cnt := countEffectiveHeaders(envPairs, items); cnt != 3 {
		t.Fatalf("expected 3 unique effective headers, got %d", cnt)
	}
	serialized := serializeMetadataItems(items)
	if serialized == "{}" {
		t.Fatalf("expected non-empty serialized metadata")
	}

	env := &db.Environment{Name: "Dev", Host: "127.0.0.1", Port: 8080, TLSEnabled: true}
	override := &db.ProjectEnvConfig{Port: 9090, BasePath: "api/v1"}
	if got := formatTargetEndpoint(env, override, true); got != "https://127.0.0.1:9090/api/v1" {
		t.Fatalf("unexpected HTTP target endpoint: %s", got)
	}
	if got := formatTargetEndpoint(env, nil, false); got != "127.0.0.1:8080" {
		t.Fatalf("unexpected gRPC target endpoint: %s", got)
	}
}
