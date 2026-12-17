package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"grpc-workbench/internal/db"
)

// MetadataItem 表示单条请求头或 Metadata 键值对
type MetadataItem struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// RestFormItem 表示 RESTful 表单或文件上传的单行参数
type RestFormItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Type  string `json:"type"` // "text" 或 "file"
}

// FileResponseInfo 表示后端返回的二进制文件下载响应结构
type FileResponseInfo struct {
	Type        string `json:"type"`
	FileName    string `json:"file_name"`
	FileSize    int64  `json:"file_size"`
	ContentType string `json:"content_type"`
	FileDataB64 string `json:"file_data_b64"`
}

// formatJSONPretty 将 JSON 字符串格式化为缩进 2 空格的易读文本
func formatJSONPretty(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "{\n  \n}", nil
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}
	return buf.String(), nil
}

// formatXMLPretty 将 XML 字符串格式化为带缩进的易读文本
func formatXMLPretty(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	dec := xml.NewDecoder(strings.NewReader(trimmed))
	var out bytes.Buffer
	enc := xml.NewEncoder(&out)
	enc.Indent("", "  ")
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid XML: %w", err)
		}
		// 跳过纯空白字符节点，避免重复空行
		if cd, ok := tok.(xml.CharData); ok && len(bytes.TrimSpace(cd)) == 0 {
			continue
		}
		if err := enc.EncodeToken(tok); err != nil {
			return "", fmt.Errorf("failed to encode XML token: %w", err)
		}
	}
	if err := enc.Flush(); err != nil {
		return "", fmt.Errorf("failed to flush XML formatter: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}

// formatByteSize 将文本字节长度格式化为 B / KB / MB
func formatByteSize(text string) string {
	n := len(text)
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%.2f MB", float64(n)/(1024.0*1024.0))
	}
}

// formatFileBytes 将文件字节数格式化为 KB / MB
func formatFileBytes(n int64) string {
	if n >= 1024*1024 {
		return fmt.Sprintf("%.2f MB", float64(n)/(1024.0*1024.0))
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
}

// formatRelativeTime 将时间戳转换为中文相对时间描述
func formatRelativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	diff := time.Since(t)
	if diff < 0 {
		diff = 0
	}
	switch {
	case diff < time.Minute:
		return "刚刚"
	case diff < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(diff.Minutes()))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(diff.Hours()))
	case diff < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(diff.Hours()/24))
	default:
		return t.Local().Format("01-02 15:04")
	}
}

// formatDateTime 将时间格式化为本地可读时间
func formatDateTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// parseFileResponseInfo 判断响应文本是否为后端封装的二进制文件下载 JSON
func parseFileResponseInfo(resp string) *FileResponseInfo {
	trimmed := strings.TrimSpace(resp)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var info FileResponseInfo
	if err := json.Unmarshal([]byte(trimmed), &info); err != nil {
		return nil
	}
	if info.Type != "file_download" || info.FileDataB64 == "" {
		return nil
	}
	return &info
}

// formatTargetEndpoint 根据环境配置与项目级端口/路径覆盖生成展示用目标地址
func formatTargetEndpoint(env *db.Environment, override *db.ProjectEnvConfig, isHTTP bool) string {
	if env == nil {
		return "未选择环境"
	}
	port := env.Port
	basePath := ""
	if override != nil {
		if override.Port > 0 {
			port = override.Port
		}
		basePath = strings.TrimSpace(override.BasePath)
	}
	if isHTTP {
		scheme := "http"
		if env.TLSEnabled {
			scheme = "https"
		}
		if basePath != "" && !strings.HasPrefix(basePath, "/") {
			basePath = "/" + basePath
		}
		return fmt.Sprintf("%s://%s:%d%s", scheme, env.Host, port, basePath)
	}
	return fmt.Sprintf("%s:%d", env.Host, port)
}

// parseMetadataItems 解析 JSON 对象或字符串数组格式的 Metadata/Headers
func parseMetadataItems(raw string) []MetadataItem {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return []MetadataItem{{Key: "", Value: "", Enabled: true}}
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(trimmed), &m); err == nil && len(m) > 0 {
		items := make([]MetadataItem, 0, len(m))
		for k, v := range m {
			items = append(items, MetadataItem{Key: k, Value: v, Enabled: true})
		}
		return items
	}
	var arr []MetadataItem
	if err := json.Unmarshal([]byte(trimmed), &arr); err == nil && len(arr) > 0 {
		return arr
	}
	return []MetadataItem{{Key: "", Value: "", Enabled: true}}
}

// serializeMetadataItems 将启用状态的 MetadataItem 列表序列化为后端所需的 JSON 对象
func serializeMetadataItems(items []MetadataItem) string {
	m := make(map[string]string)
	for _, item := range items {
		k := strings.TrimSpace(item.Key)
		if item.Enabled && k != "" {
			m[k] = item.Value
		}
	}
	if len(m) == 0 {
		return "{}"
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// parseEnvMetadataPairs 解析环境预设的公共 Metadata/Headers
func parseEnvMetadataPairs(raw string) []MetadataItem {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
		return nil
	}
	pairs := make([]MetadataItem, 0, len(m))
	for k, v := range m {
		if strings.TrimSpace(k) != "" {
			pairs = append(pairs, MetadataItem{Key: k, Value: v, Enabled: true})
		}
	}
	return pairs
}

// countEffectiveHeaders 统计环境继承项与单次启用项按小写 key 去重后的请求头总数
func countEffectiveHeaders(envPairs []MetadataItem, items []MetadataItem) int {
	keys := make(map[string]struct{})
	for _, p := range envPairs {
		if k := strings.ToLower(strings.TrimSpace(p.Key)); k != "" {
			keys[k] = struct{}{}
		}
	}
	for _, it := range items {
		if it.Enabled {
			if k := strings.ToLower(strings.TrimSpace(it.Key)); k != "" {
				keys[k] = struct{}{}
			}
		}
	}
	return len(keys)
}

// isMetadataEqual 比较两组 MetadataItem 序列化后的生效结果是否一致
func isMetadataEqual(a, b []MetadataItem) bool {
	return serializeMetadataItems(a) == serializeMetadataItems(b)
}

// parseRestFormItems 解析 RESTful Form Data / File Upload JSON 数组
func parseRestFormItems(raw string, defaultType string) []RestFormItem {
	var items []RestFormItem
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &items); err == nil && len(items) > 0 {
		return items
	}
	if defaultType == "file" {
		return []RestFormItem{{Key: "file1", Value: "", Type: "file"}}
	}
	return []RestFormItem{{Key: "field1", Value: "value1", Type: "text"}}
}

// serializeRestFormItems 将 RESTful 表单项序列化为 JSON 数组字符串
func serializeRestFormItems(items []RestFormItem) string {
	data, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// splitRestMethodName 拆分 RESTful 方法名称 "GET - /api/users" 为 HTTP 动词和路径
func splitRestMethodName(methodName string) (httpMethod string, path string) {
	parts := strings.SplitN(methodName, " - ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	return "GET", methodName
}
