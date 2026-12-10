package soap

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// NewHTTPClient 构造支持连接池复用的 SOAP HTTP 客户端，跳过自签名 TLS 证书校验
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

// InvokeSOAP 执行单次 SOAP HTTP 请求（兼容 SOAP 1.1 与 SOAP 1.2）
func InvokeSOAP(
	endpointPath string,
	host string,
	port int,
	tlsEnabled bool,
	soapVersion string,
	soapAction string,
	metadataJSON string,
	requestXML string,
	timeoutSec int,
) (*CallResult, error) {
	return InvokeSOAPWithClient(
		context.Background(),
		nil,
		endpointPath,
		host,
		port,
		tlsEnabled,
		soapVersion,
		soapAction,
		metadataJSON,
		requestXML,
		timeoutSec,
	)
}

// InvokeSOAPWithClient 使用可复用 HTTP 客户端与上下文执行 SOAP 请求
func InvokeSOAPWithClient(
	parentCtx context.Context,
	client *http.Client,
	endpointPath string,
	host string,
	port int,
	tlsEnabled bool,
	soapVersion string,
	soapAction string,
	metadataJSON string,
	requestXML string,
	timeoutSec int,
) (*CallResult, error) {
	// 1. 组装目标请求 URL
	reqURL, err := buildTargetURL(host, port, tlsEnabled, endpointPath)
	if err != nil {
		return nil, err
	}

	// 2. 解析用户自定义请求头
	headers := make(map[string]string)
	if metadataJSON != "" && metadataJSON != "{}" {
		_ = json.Unmarshal([]byte(metadataJSON), &headers)
	}

	// 3. 构造 HTTP POST 请求
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx := parentCtx
	var cancel context.CancelFunc
	if timeoutSec > 0 {
		ctx, cancel = context.WithTimeout(parentCtx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, strings.NewReader(requestXML))
	if err != nil {
		return nil, fmt.Errorf("failed to create soap http request: %w", err)
	}

	// 4. 设置 SOAP 1.1 / 1.2 标准协议头，若用户显式传入同名头则优先尊重用户配置
	normVersion := NormalizeSOAPVersion(soapVersion)
	trimmedAction := strings.TrimSpace(soapAction)

	if normVersion == VersionSOAP12 {
		ct := "application/soap+xml; charset=utf-8"
		if trimmedAction != "" {
			ct = fmt.Sprintf(`application/soap+xml; charset=utf-8; action="%s"`, strings.Trim(trimmedAction, `"`))
		}
		if !hasHeaderCaseInsensitive(headers, "Content-Type") {
			req.Header.Set("Content-Type", ct)
		}
	} else {
		if !hasHeaderCaseInsensitive(headers, "Content-Type") {
			req.Header.Set("Content-Type", "text/xml; charset=utf-8")
		}
		if trimmedAction != "" && !hasHeaderCaseInsensitive(headers, "SOAPAction") {
			req.Header.Set("SOAPAction", fmt.Sprintf(`"%s"`, strings.Trim(trimmedAction, `"`)))
		}
	}

	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	// 5. 发送请求并读取响应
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

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		result.Status = resp.Status
		result.ErrorMessage = fmt.Sprintf("failed to read soap response body: %v", err)
		return result, nil
	}

	result.ContentType = resp.Header.Get("Content-Type")
	rawResp := string(respBytes)
	if formatted, fmtErr := FormatXML(rawResp); fmtErr == nil && strings.TrimSpace(formatted) != "" {
		result.ResponseXML = formatted
	} else {
		result.ResponseXML = rawResp
	}

	// 6. 检查是否存在 SOAP 1.1 或 SOAP 1.2 Fault
	if faultCode, faultMsg, isFault := detectSOAPFault(respBytes); isFault {
		result.IsFault = true
		result.Status = fmt.Sprintf("SOAP_FAULT (%s)", resp.Status)
		if faultCode != "" && faultMsg != "" {
			result.ErrorMessage = fmt.Sprintf("[%s] %s", faultCode, faultMsg)
		} else if faultMsg != "" {
			result.ErrorMessage = faultMsg
		} else if faultCode != "" {
			result.ErrorMessage = faultCode
		} else {
			result.ErrorMessage = "SOAP Fault returned by server"
		}
		return result, nil
	}

	result.Status = resp.Status
	if resp.StatusCode >= 400 {
		result.ErrorMessage = fmt.Sprintf("HTTP error %s", resp.Status)
	}
	return result, nil
}

// buildTargetURL 根据环境配置与接口路径构造完整请求 URL
func buildTargetURL(host string, port int, tlsEnabled bool, endpointPath string) (string, error) {
	trimmedHost := strings.TrimSpace(host)
	trimmedPath := strings.TrimSpace(endpointPath)

	// 若未配置 host 但路径本身为完整 URL，则直接使用路径
	if trimmedHost == "" && (strings.HasPrefix(trimmedPath, "http://") || strings.HasPrefix(trimmedPath, "https://")) {
		return trimmedPath, nil
	}
	if trimmedHost == "" {
		return "", fmt.Errorf("target host cannot be empty")
	}

	baseURL := trimmedHost
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		scheme := "http"
		if tlsEnabled {
			scheme = "https"
		}
		if port > 0 {
			baseURL = fmt.Sprintf("%s://%s:%d", scheme, trimmedHost, port)
		} else {
			baseURL = fmt.Sprintf("%s://%s", scheme, trimmedHost)
		}
	}

	if trimmedPath == "" || trimmedPath == "/" {
		return strings.TrimSuffix(baseURL, "/") + "/", nil
	}
	if strings.HasPrefix(trimmedPath, "http://") || strings.HasPrefix(trimmedPath, "https://") {
		return trimmedPath, nil
	}
	return strings.TrimSuffix(baseURL, "/") + "/" + strings.TrimPrefix(trimmedPath, "/"), nil
}

func hasHeaderCaseInsensitive(headers map[string]string, target string) bool {
	for k := range headers {
		if strings.EqualFold(strings.TrimSpace(k), target) {
			return true
		}
	}
	return false
}

// detectSOAPFault 解析 SOAP 1.1 或 SOAP 1.2 的 Fault 节点
func detectSOAPFault(data []byte) (code string, reason string, found bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || !bytes.HasPrefix(trimmed, []byte("<")) {
		return "", "", false
	}

	decoder := xml.NewDecoder(bytes.NewReader(trimmed))
	var stack []string
	inFault := false

	for {
		tok, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			stack = append(stack, local)
			if local == "fault" {
				inFault = true
				found = true
			}
		case xml.EndElement:
			if len(stack) > 0 {
				if stack[len(stack)-1] == "fault" {
					inFault = false
				}
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if !inFault || len(stack) == 0 {
				continue
			}
			val := strings.TrimSpace(string(t))
			if val == "" {
				continue
			}
			cur := stack[len(stack)-1]
			parent := ""
			if len(stack) >= 2 {
				parent = stack[len(stack)-2]
			}
			// SOAP 1.1: <faultcode>, <faultstring>
			if cur == "faultcode" && code == "" {
				code = val
			} else if cur == "faultstring" && reason == "" {
				reason = val
			} else if cur == "value" && parent == "code" && code == "" {
				// SOAP 1.2: <Code><Value>...</Value></Code>
				code = val
			} else if cur == "text" && parent == "reason" && reason == "" {
				// SOAP 1.2: <Reason><Text>...</Text></Reason>
				reason = val
			}
		}
	}

	return code, reason, found
}

// FormatXML 对 XML 字符串进行安全缩进美化，同时保留命名空间前缀与原始文本内容
func FormatXML(input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", nil
	}

	type xmlNode struct {
		name      string
		attrs     []xml.Attr
		children  []*xmlNode
		text      string
		comments  []string
		procInst  string
		isElement bool
	}

	// 若包含 XML 声明头则保留
	var decl string
	rest := trimmed
	if strings.HasPrefix(rest, "<?xml") {
		if endIdx := strings.Index(rest, "?>"); endIdx != -1 {
			decl = rest[:endIdx+2]
			rest = strings.TrimSpace(rest[endIdx+2:])
		}
	}

	// 简单词法扫描保留原始前缀（encoding/xml Decoder 会展开命名空间到 Space，导致丢失前缀，因此自行按栈格式化）
	var out strings.Builder
	if decl != "" {
		out.WriteString(decl)
		out.WriteByte('\n')
	}

	tokens := tokenizeRawXML(rest)
	if len(tokens) == 0 {
		return trimmed, nil
	}

	depth := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		trimmedTok := strings.TrimSpace(tok)
		if trimmedTok == "" {
			continue
		}

		if strings.HasPrefix(trimmedTok, "<!--") {
			writeIndent(&out, depth)
			out.WriteString(trimmedTok)
			out.WriteByte('\n')
			continue
		}

		if strings.HasPrefix(trimmedTok, "<?") || strings.HasPrefix(trimmedTok, "<!") {
			writeIndent(&out, depth)
			out.WriteString(trimmedTok)
			out.WriteByte('\n')
			continue
		}

		if strings.HasPrefix(trimmedTok, "</") {
			depth--
			if depth < 0 {
				depth = 0
			}
			writeIndent(&out, depth)
			out.WriteString(trimmedTok)
			out.WriteByte('\n')
			continue
		}

		if strings.HasPrefix(trimmedTok, "<") {
			isSelfClosing := strings.HasSuffix(trimmedTok, "/>")
			if !isSelfClosing && i+2 < len(tokens) {
				nextText := strings.TrimSpace(tokens[i+1])
				nextClose := strings.TrimSpace(tokens[i+2])
				if nextText != "" && !strings.HasPrefix(nextText, "<") && strings.HasPrefix(nextClose, "</") {
					// 单行文本叶子节点：<tag>text</tag>
					writeIndent(&out, depth)
					out.WriteString(trimmedTok)
					out.WriteString(nextText)
					out.WriteString(nextClose)
					out.WriteByte('\n')
					i += 2
					continue
				}
			}
			// 检查空元素紧跟闭合标签：<tag></tag>
			if !isSelfClosing && i+1 < len(tokens) {
				nextClose := strings.TrimSpace(tokens[i+1])
				if strings.HasPrefix(nextClose, "</") {
					writeIndent(&out, depth)
					out.WriteString(trimmedTok)
					out.WriteString(nextClose)
					out.WriteByte('\n')
					i++
					continue
				}
			}

			writeIndent(&out, depth)
			out.WriteString(trimmedTok)
			out.WriteByte('\n')
			if !isSelfClosing {
				depth++
			}
			continue
		}

		// 纯文本节点
		writeIndent(&out, depth)
		out.WriteString(trimmedTok)
		out.WriteByte('\n')
	}

	return strings.TrimRight(out.String(), "\r\n"), nil
}

func writeIndent(buf *strings.Builder, depth int) {
	for i := 0; i < depth; i++ {
		buf.WriteString("  ")
	}
}

// tokenizeRawXML 将 XML 字符串切分为标签、注释与文本 token，保留原始前缀与属性引号
func tokenizeRawXML(s string) []string {
	var tokens []string
	n := len(s)
	i := 0
	for i < n {
		if s[i] == '<' {
			// 处理注释
			if strings.HasPrefix(s[i:], "<!--") {
				end := strings.Index(s[i+4:], "-->")
				if end == -1 {
					tokens = append(tokens, s[i:])
					break
				}
				tokens = append(tokens, s[i:i+4+end+3])
				i += 4 + end + 3
				continue
			}
			// 处理 CDATA
			if strings.HasPrefix(s[i:], "<![CDATA[") {
				end := strings.Index(s[i+9:], "]]>")
				if end == -1 {
					tokens = append(tokens, s[i:])
					break
				}
				tokens = append(tokens, s[i:i+9+end+3])
				i += 9 + end + 3
				continue
			}
			// 普通标签或处理指令：注意跳过属性值内部的 '>'
			j := i + 1
			var quote byte
			for j < n {
				c := s[j]
				if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else {
					if c == '"' || c == '\'' {
						quote = c
					} else if c == '>' {
						j++
						break
					}
				}
				j++
			}
			tokens = append(tokens, s[i:j])
			i = j
		} else {
			next := strings.IndexByte(s[i:], '<')
			if next == -1 {
				if strings.TrimSpace(s[i:]) != "" {
					tokens = append(tokens, s[i:])
				}
				break
			}
			if strings.TrimSpace(s[i:i+next]) != "" {
				tokens = append(tokens, s[i:i+next])
			}
			i += next
		}
	}
	return tokens
}
