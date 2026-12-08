package restful

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CallResult struct {
	ResponseJSON string        `json:"response_json"`
	Status       string        `json:"status"`
	ErrorMessage string        `json:"error_message"`
	Elapsed      time.Duration `json:"elapsed"`
	IsFile       bool          `json:"is_file"`
	FileName     string        `json:"file_name"`
	FileDataB64  string        `json:"file_data_b64"`
	ContentType  string        `json:"content_type"`
	FileSize     int64         `json:"file_size"`
}

type FormItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Type  string `json:"type"` // "text" or "file"
}

func parseContentDispositionFilename(disposition string) string {
	if disposition == "" {
		return ""
	}
	// 1. Try filename*=UTF-8''...
	if idx := strings.Index(strings.ToLower(disposition), "filename*="); idx != -1 {
		val := disposition[idx+len("filename*="):]
		if semicolon := strings.Index(val, ";"); semicolon != -1 {
			val = val[:semicolon]
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if strings.HasPrefix(strings.ToLower(val), "utf-8''") {
			rawEnc := val[7:]
			if decoded, err := url.QueryUnescape(rawEnc); err == nil {
				return decoded
			}
		}
	}
	// 2. Try filename="..." or filename=...
	if idx := strings.Index(strings.ToLower(disposition), "filename="); idx != -1 {
		val := disposition[idx+len("filename="):]
		if semicolon := strings.Index(val, ";"); semicolon != -1 {
			val = val[:semicolon]
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if val != "" {
			if decoded, err := url.QueryUnescape(val); err == nil {
				return decoded
			}
			return val
		}
	}
	return ""
}

// NewHTTPClient 构造支持连接池复用的 HTTP 客户端，供批量并发请求共享连接
func NewHTTPClient(concurrency int) (*http.Client, *http.Transport) {
	poolSize := concurrency
	if poolSize < 10 {
		poolSize = 10
	}
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:        poolSize * 2,
		MaxIdleConnsPerHost: poolSize,
		MaxConnsPerHost:     poolSize,
		IdleConnTimeout:     90 * time.Second,
	}
	client := &http.Client{
		Transport: tr,
	}
	return client, tr
}

// InvokeRESTful executes a dynamic REST HTTP call
func InvokeRESTful(
	httpMethod string,
	path string,
	host string,
	port int,
	tlsEnabled bool,
	metadataJSON string,
	requestJSON string,
	requestType string,
	timeoutSec int,
) (*CallResult, error) {
	return InvokeRESTfulWithClient(
		context.Background(),
		nil,
		httpMethod,
		path,
		host,
		port,
		tlsEnabled,
		metadataJSON,
		requestJSON,
		requestType,
		timeoutSec,
	)
}

// InvokeRESTfulWithClient 使用传入上下文与可复用 HTTP 客户端执行 REST 请求，支持并发复用与外部取消
func InvokeRESTfulWithClient(
	parentCtx context.Context,
	client *http.Client,
	httpMethod string,
	path string,
	host string,
	port int,
	tlsEnabled bool,
	metadataJSON string,
	requestJSON string,
	requestType string,
	timeoutSec int,
) (*CallResult, error) {
	// 1. Reconstruct target URL
	baseURL := host
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		scheme := "http"
		if tlsEnabled {
			scheme = "https"
		}
		if port > 0 {
			baseURL = fmt.Sprintf("%s://%s:%d", scheme, host, port)
		} else {
			baseURL = fmt.Sprintf("%s://%s", scheme, host)
		}
	}

	reqURL := strings.TrimSuffix(baseURL, "/") + "/" + strings.TrimPrefix(path, "/")

	// 2. Parse request items (for form-data/file/query params)
	var formItems []FormItem
	if requestJSON != "" && requestJSON != "{}" && requestJSON != "[]" {
		if err := json.Unmarshal([]byte(requestJSON), &formItems); err != nil {
			// If it's not a JSON array, check if it's a JSON object map
			var objMap map[string]interface{}
			if err := json.Unmarshal([]byte(requestJSON), &objMap); err == nil {
				for k, v := range objMap {
					formItems = append(formItems, FormItem{
						Key:   k,
						Value: fmt.Sprintf("%v", v),
						Type:  "text",
					})
				}
			}
		}
	}

	// 3. Prepare headers
	headers := make(map[string]string)
	if metadataJSON != "" && metadataJSON != "{}" {
		_ = json.Unmarshal([]byte(metadataJSON), &headers)
	}

	// 4. Setup request body and content type
	var bodyReader io.Reader
	var contentType string

	methodUpper := strings.ToUpper(httpMethod)
	isBodyMethod := methodUpper == "POST" || methodUpper == "PUT" || methodUpper == "PATCH" || methodUpper == "DELETE"

	if isBodyMethod {
		switch requestType {
		case "json":
			bodyReader = strings.NewReader(requestJSON)
			contentType = "application/json"
		case "form-data":
			val := url.Values{}
			for _, item := range formItems {
				if item.Key != "" && item.Type != "file" {
					val.Add(item.Key, item.Value)
				}
			}
			bodyReader = strings.NewReader(val.Encode())
			contentType = "application/x-www-form-urlencoded"
		case "file":
			bodyBuf := &bytes.Buffer{}
			writer := multipart.NewWriter(bodyBuf)
			for _, item := range formItems {
				if item.Key == "" {
					continue
				}
				if item.Type == "file" {
					if item.Value == "" {
						continue
					}
					file, err := os.Open(item.Value)
					if err != nil {
						writer.Close()
						return &CallResult{
							Status:       "FILE_ERROR",
							ErrorMessage: fmt.Sprintf("failed to open upload file %q: %v", item.Value, err),
						}, nil
					}
					part, err := writer.CreateFormFile(item.Key, filepath.Base(item.Value))
					if err != nil {
						file.Close()
						writer.Close()
						return nil, err
					}
					_, _ = io.Copy(part, file)
					file.Close()
				} else {
					_ = writer.WriteField(item.Key, item.Value)
				}
			}
			writer.Close()
			bodyReader = bodyBuf
			contentType = writer.FormDataContentType()
		default:
			bodyReader = strings.NewReader(requestJSON)
		}
	} else {
		// GET, HEAD, OPTIONS requests: Append form parameters to the URL query string
		if len(formItems) > 0 {
			parsedURL, err := url.Parse(reqURL)
			if err == nil {
				q := parsedURL.Query()
				for _, item := range formItems {
					if item.Key != "" && item.Type != "file" {
						q.Add(item.Key, item.Value)
					}
				}
				parsedURL.RawQuery = q.Encode()
				reqURL = parsedURL.String()
			}
		}
	}

	// 5. Build http.Request
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx := parentCtx
	var cancel context.CancelFunc
	if timeoutSec > 0 {
		ctx, cancel = context.WithTimeout(parentCtx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, methodUpper, reqURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}

	// Set headers
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	// 6. Execute Request
	if client == nil {
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		client = &http.Client{
			Transport: tr,
		}
	}

	startTime := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(startTime)

	result := &CallResult{
		Elapsed: elapsed,
	}

	if err != nil {
		result.Status = "HTTP_ERROR"
		result.ErrorMessage = err.Error()
		return result, nil
	}
	defer resp.Body.Close()

	// 7. Parse response body
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		result.Status = resp.Status
		result.ErrorMessage = fmt.Sprintf("failed to read response body: %v", err)
		return result, nil
	}

	result.Status = resp.Status
	respContentType := resp.Header.Get("Content-Type")
	respDisposition := resp.Header.Get("Content-Disposition")

	filename := parseContentDispositionFilename(respDisposition)
	lowerDisposition := strings.ToLower(respDisposition)
	isAttachment := strings.Contains(lowerDisposition, "attachment") || filename != ""

	lowerCT := strings.ToLower(respContentType)
	isBinaryType := strings.HasPrefix(lowerCT, "application/octet-stream") ||
		strings.HasPrefix(lowerCT, "application/pdf") ||
		strings.HasPrefix(lowerCT, "application/zip") ||
		strings.HasPrefix(lowerCT, "application/x-zip") ||
		strings.HasPrefix(lowerCT, "application/vnd.") ||
		strings.HasPrefix(lowerCT, "application/msword") ||
		strings.HasPrefix(lowerCT, "image/") ||
		strings.HasPrefix(lowerCT, "audio/") ||
		strings.HasPrefix(lowerCT, "video/") ||
		strings.HasPrefix(lowerCT, "application/x-tar") ||
		strings.HasPrefix(lowerCT, "application/x-gzip")

	// Determine if response is a file download
	isFile := isAttachment || (isBinaryType && !strings.Contains(lowerCT, "json") && !strings.Contains(lowerCT, "xml") && !strings.Contains(lowerCT, "html"))

	if isFile {
		if filename == "" {
			// Infer filename from URL path
			if u, parseErr := url.Parse(reqURL); parseErr == nil {
				base := filepath.Base(u.Path)
				if base != "" && base != "." && base != "/" {
					filename = base
				}
			}
			if filename == "" {
				filename = "download_file"
			}
		}

		b64Data := base64.StdEncoding.EncodeToString(respBytes)
		result.IsFile = true
		result.FileName = filename
		result.FileDataB64 = b64Data
		result.ContentType = respContentType
		result.FileSize = int64(len(respBytes))

		// Pack as JSON string metadata for UI history and rendering
		fileMeta := map[string]interface{}{
			"__is_file__":   true,
			"file_name":     filename,
			"content_type":  respContentType,
			"file_size":     len(respBytes),
			"file_data_b64": b64Data,
		}
		if metaBytes, err := json.Marshal(fileMeta); err == nil {
			result.ResponseJSON = string(metaBytes)
		} else {
			result.ResponseJSON = fmt.Sprintf("[File Stream Response]\nFileName: %s\nContentType: %s\nSize: %d bytes", filename, respContentType, len(respBytes))
		}
		return result, nil
	}

	// Try to format response as pretty-printed JSON if it's JSON content
	var prettyBuf bytes.Buffer
	if json.Indent(&prettyBuf, respBytes, "", "  ") == nil {
		result.ResponseJSON = prettyBuf.String()
	} else {
		result.ResponseJSON = string(respBytes)
	}

	return result, nil
}

