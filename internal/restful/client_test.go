package restful

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvokeRESTful_GET(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET request, got %s", r.Method)
		}
		q := r.URL.Query()
		if q.Get("name") != "Alice" || q.Get("age") != "20" {
			t.Errorf("unexpected query parameters: %v", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("failed to parse server url: %v", err)
	}

	host := u.Hostname()
	port := 80
	if u.Port() != "" {
		var portVal int
		_, _ = fmt.Sscanf(u.Port(), "%d", &portVal)
		port = portVal
	}

	// Request JSON contains a serialized array of query parameters
	requestJSON := `[
		{"key": "name", "value": "Alice", "type": "text"},
		{"key": "age", "value": "20", "type": "text"}
	]`

	res, err := InvokeRESTful("GET", "/api/test", host, port, false, "{}", requestJSON, "form-data", 10)
	if err != nil {
		t.Fatalf("failed to invoke RESTful GET: %v", err)
	}

	if !strings.Contains(res.Status, "200") {
		t.Errorf("expected 200 status, got %q", res.Status)
	}
	if !strings.Contains(res.ResponseJSON, `"status": "ok"`) {
		t.Errorf("unexpected response: %s", res.ResponseJSON)
	}
}

func TestInvokeRESTful_POST_JSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST request, got %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected Content-Type application/json, got %q", r.Header.Get("Content-Type"))
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"hello":"world"`) {
			t.Errorf("unexpected body content: %s", string(body))
		}
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("failed to parse url: %v", err)
	}

	host := u.Hostname()
	port := 80
	if u.Port() != "" {
		_, _ = fmt.Sscanf(u.Port(), "%d", &port)
	}

	res, err := InvokeRESTful("POST", "/api/test", host, port, false, "{}", `{"hello":"world"}`, "json", 10)
	if err != nil {
		t.Fatalf("failed: %v", err)
	}

	if !strings.Contains(res.Status, "200") {
		t.Errorf("expected 200 status, got %q", res.Status)
	}
}

func TestInvokeRESTful_POST_Form(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST request, got %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("expected urlencoded content type, got %s", r.Header.Get("Content-Type"))
		}
		err := r.ParseForm()
		if err != nil {
			t.Errorf("failed to parse form: %v", err)
		}
		if r.FormValue("name") != "Bob" {
			t.Errorf("expected name Bob, got %s", r.FormValue("name"))
		}
		_, _ = w.Write([]byte(`ok`))
	}))
	defer server.Close()

	u, _ := url.Parse(server.URL)
	host := u.Hostname()
	port := 80
	if u.Port() != "" {
		_, _ = fmt.Sscanf(u.Port(), "%d", &port)
	}

	requestJSON := `[{"key": "name", "value": "Bob", "type": "text"}]`
	res, err := InvokeRESTful("POST", "/api/form", host, port, false, "{}", requestJSON, "form-data", 10)
	if err != nil {
		t.Fatalf("failed: %v", err)
	}

	if !strings.Contains(res.Status, "200") {
		t.Errorf("expected 200 status, got %s", res.Status)
	}
}

func TestInvokeRESTful_POST_FileUpload(t *testing.T) {
	// Create a temp file to upload
	tmpFile, err := os.CreateTemp("", "test-upload-*.txt")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	_, _ = tmpFile.Write([]byte("Hello uploaded file!"))
	tmpFile.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if !strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			t.Errorf("expected multipart Content-Type, got %q", r.Header.Get("Content-Type"))
		}
		// Read multipart form
		err := r.ParseMultipartForm(10 << 20)
		if err != nil {
			t.Errorf("failed to parse multipart form: %v", err)
		}
		if r.FormValue("desc") != "test file upload" {
			t.Errorf("expected desc 'test file upload', got %q", r.FormValue("desc"))
		}
		file, header, err := r.FormFile("attachment")
		if err != nil {
			t.Errorf("failed to get form file: %v", err)
		}
		defer file.Close()
		
		if !strings.Contains(header.Filename, "test-upload-") {
			t.Errorf("unexpected filename: %s", header.Filename)
		}
		content, _ := io.ReadAll(file)
		if string(content) != "Hello uploaded file!" {
			t.Errorf("unexpected file content: %s", string(content))
		}
		
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	u, _ := url.Parse(server.URL)
	host := u.Hostname()
	port := 80
	if u.Port() != "" {
		_, _ = fmt.Sscanf(u.Port(), "%d", &port)
	}

	requestJSONItems := []FormItem{
		{Key: "desc", Value: "test file upload", Type: "text"},
		{Key: "attachment", Value: filepath.ToSlash(tmpFile.Name()), Type: "file"},
	}
	requestJSONBytes, _ := json.Marshal(requestJSONItems)

	res, err := InvokeRESTful("POST", "/api/upload", host, port, false, "{}", string(requestJSONBytes), "file", 10)
	if err != nil {
		t.Fatalf("failed: %v", err)
	}

	if !strings.Contains(res.Status, "200") {
		t.Errorf("expected 200, got %s", res.Status)
	}
}
