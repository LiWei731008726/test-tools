package soap

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	// VersionSOAP11 表示 SOAP 1.1 协议版本
	VersionSOAP11 = "soap11"
	// VersionSOAP12 表示 SOAP 1.2 协议版本
	VersionSOAP12 = "soap12"

	// SOAP11EnvelopeNS 为 SOAP 1.1 Envelope 标准命名空间
	SOAP11EnvelopeNS = "http://schemas.xmlsoap.org/soap/envelope/"
	// SOAP12EnvelopeNS 为 SOAP 1.2 Envelope 标准命名空间
	SOAP12EnvelopeNS = "http://www.w3.org/2003/05/soap-envelope"
)

// ParsedExample 表示从 Apifox 用例或 SoapUI Call 解析出的预设请求样例
type ParsedExample struct {
	Name         string `json:"name"`
	RequestBody  string `json:"request_body"`
	MetadataJSON string `json:"metadata_json"`
}

// ParsedOperation 表示从 WSDL / Apifox / SoapUI 解析出的单个 SOAP 操作
type ParsedOperation struct {
	ServiceName     string          `json:"service_name"`       // 服务名或目录分组名，映射至 rpc_methods.PackageName
	EndpointPath    string          `json:"endpoint_path"`      // HTTP 请求路径，映射至 rpc_methods.ServiceName
	EndpointURL     string          `json:"endpoint_url"`       // 原始完整地址（供参考与默认模板）
	OperationName   string          `json:"operation_name"`     // 操作名称，映射至 rpc_methods.MethodName
	SOAPVersion     string          `json:"soap_version"`       // "soap11" 或 "soap12"，映射至 rpc_methods.RequestType
	SOAPAction      string          `json:"soap_action"`        // SOAPAction 头或 action 参数
	Namespace       string          `json:"namespace"`          // 目标命名空间
	RequestTemplate string          `json:"request_template"`   // 默认 XML 请求模板
	ContentType     string          `json:"content_type"`       // 默认 Content-Type
	Examples        []ParsedExample `json:"examples,omitempty"` // 关联的预设请求样例列表
}

// MethodMeta 序列化后存储在 rpc_methods.ResponseType 字段中，避免破坏现有数据库表结构
type MethodMeta struct {
	SOAPAction      string `json:"soap_action"`
	Namespace       string `json:"namespace"`
	EndpointURL     string `json:"endpoint_url"`
	RequestTemplate string `json:"request_template"`
	ContentType     string `json:"content_type"`
}

// SOAPSourceFile 表示需要持久化的 WSDL / XSD 源码文件
type SOAPSourceFile struct {
	RelativePath string `json:"relative_path"`
	Content      string `json:"content"`
	ContentHash  string `json:"content_hash"`
}

// CallResult 表示单次 SOAP HTTP 调用的返回结果
type CallResult struct {
	ResponseXML  string        `json:"response_xml"`
	Status       string        `json:"status"`
	IsFault      bool          `json:"is_fault"`
	ErrorMessage string        `json:"error_message"`
	Elapsed      time.Duration `json:"elapsed"`
	ContentType  string        `json:"content_type"`
}

// MarshalMethodMeta 将 MethodMeta 序列化为 JSON 字符串
func MarshalMethodMeta(meta MethodMeta) string {
	b, err := json.Marshal(meta)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// UnmarshalMethodMeta 从字符串反序列化 MethodMeta，异常时返回零值结构体
func UnmarshalMethodMeta(raw string) MethodMeta {
	var meta MethodMeta
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return meta
	}
	_ = json.Unmarshal([]byte(trimmed), &meta)
	return meta
}

// NormalizeSOAPVersion 规范化 SOAP 版本标识，默认返回 soap11
func NormalizeSOAPVersion(v string) string {
	lower := strings.ToLower(strings.TrimSpace(v))
	if lower == VersionSOAP12 || lower == "1.2" || lower == "1_2" || strings.Contains(lower, "12") || strings.Contains(lower, "1.2") {
		return VersionSOAP12
	}
	return VersionSOAP11
}

// DefaultContentType 根据 SOAP 版本返回默认 Content-Type
func DefaultContentType(version string) string {
	if NormalizeSOAPVersion(version) == VersionSOAP12 {
		return "application/soap+xml; charset=utf-8"
	}
	return "text/xml; charset=utf-8"
}

// BuildDefaultEnvelope 构造通用的 SOAP 1.1 / 1.2 请求信封模板
func BuildDefaultEnvelope(version, opName, namespace string) string {
	envNS := SOAP11EnvelopeNS
	if NormalizeSOAPVersion(version) == VersionSOAP12 {
		envNS = SOAP12EnvelopeNS
	}
	op := strings.TrimSpace(opName)
	if op == "" {
		op = "Request"
	}
	nsAttr := ""
	if strings.TrimSpace(namespace) != "" {
		nsAttr = fmt.Sprintf(` xmlns="%s"`, escapeXMLAttr(strings.TrimSpace(namespace)))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<soapenv:Envelope xmlns:soapenv="%s">
  <soapenv:Header/>
  <soapenv:Body>
    <%s%s/>
  </soapenv:Body>
</soapenv:Envelope>`, envNS, op, nsAttr)
}

func escapeXMLAttr(s string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		`"`, "&quot;",
		"<", "&lt;",
		">", "&gt;",
	)
	return replacer.Replace(s)
}
