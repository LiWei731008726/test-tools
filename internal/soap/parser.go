package soap

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ParseSOAPExport 自动识别并解析 WSDL XML、含外部 XSD 的 ZIP、Apifox JSON 或 SoapUI XML
func ParseSOAPExport(data []byte, filename string) ([]ParsedOperation, string, []SOAPSourceFile, error) {
	if len(data) == 0 {
		return nil, "", nil, fmt.Errorf("empty SOAP configuration payload")
	}

	lowerName := strings.ToLower(strings.TrimSpace(filename))
	trimmed := bytes.TrimSpace(data)

	// 1. 检测 ZIP 压缩包（按扩展名或 PK 魔数）
	isZIP := strings.HasSuffix(lowerName, ".zip") ||
		(len(data) >= 4 && data[0] == 0x50 && data[1] == 0x4B && data[2] == 0x03 && data[3] == 0x04)
	if isZIP {
		ops, sourceType, files, err := parseSOAPZip(data)
		if err != nil {
			return nil, "", nil, fmt.Errorf("failed to parse SOAP ZIP archive: %w", err)
		}
		return ops, sourceType, files, nil
	}

	// 2. 检测 Apifox JSON
	contentStr := string(trimmed)
	if strings.HasSuffix(lowerName, ".json") || strings.HasPrefix(contentStr, "{") || strings.HasPrefix(contentStr, "[") {
		if strings.Contains(contentStr, `"apiCollection"`) {
			ops, err := ParseApifoxSOAPJSON(data)
			if err != nil {
				return nil, "", nil, fmt.Errorf("failed to parse Apifox SOAP JSON: %w", err)
			}
			return ops, "apifox_soap_json", nil, nil
		}
		return nil, "", nil, fmt.Errorf("unsupported JSON format for SOAP project; please import an Apifox project JSON")
	}

	// 3. 检测 SoapUI XML
	if strings.Contains(contentStr, "<con:soapui-project") || strings.Contains(contentStr, "<soapui-project") {
		ops, err := ParseSoapUISOAPXML(data)
		if err != nil {
			return nil, "", nil, fmt.Errorf("failed to parse SoapUI SOAP XML: %w", err)
		}
		return ops, "soapui_soap_xml", nil, nil
	}

	// 4. 默认按标准 WSDL 1.1 / 2.0 XML 解析
	ops, err := parseWSDLDocument(data, filepath.Base(filename), nil)
	if err != nil {
		return nil, "", nil, fmt.Errorf("failed to parse WSDL document: %w", err)
	}
	return ops, "wsdl_xml", nil, nil
}

// ParseSOAPFromURL 从在线 URL（如 ?wsdl）拉取并递归解析外部 WSDL / XSD
func ParseSOAPFromURL(wsdlURL string) ([]ParsedOperation, string, []SOAPSourceFile, []byte, string, error) {
	trimmedURL := strings.TrimSpace(wsdlURL)
	if trimmedURL == "" {
		return nil, "", nil, nil, "", fmt.Errorf("WSDL URL cannot be empty")
	}

	httpClient := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	fetchURL := func(target string) ([]byte, string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, "", fmt.Errorf("failed to create request for %s: %w", target, err)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("failed to fetch %s: %w", target, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("unexpected HTTP status %s for %s", resp.Status, target)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, "", fmt.Errorf("failed to read body from %s: %w", target, err)
		}
		return body, resp.Header.Get("Content-Type"), nil
	}

	rootBytes, ct, err := fetchURL(trimmedURL)
	if err != nil {
		return nil, "", nil, nil, "", err
	}

	inferredName := inferFilenameFromURL(trimmedURL, ct)

	// 若 URL 返回的是 ZIP / Apifox JSON / SoapUI XML，直接走统一解析
	trimmedRoot := bytes.TrimSpace(rootBytes)
	isZIP := strings.HasSuffix(strings.ToLower(inferredName), ".zip") ||
		(len(rootBytes) >= 4 && rootBytes[0] == 0x50 && rootBytes[1] == 0x4B && rootBytes[2] == 0x03 && rootBytes[3] == 0x04)
	if isZIP || strings.HasPrefix(string(trimmedRoot), "{") ||
		strings.Contains(string(trimmedRoot), "<con:soapui-project") ||
		strings.Contains(string(trimmedRoot), "<soapui-project") {
		ops, srcType, files, parseErr := ParseSOAPExport(rootBytes, inferredName)
		if parseErr != nil {
			return nil, "", nil, nil, "", parseErr
		}
		return ops, srcType, files, rootBytes, inferredName, nil
	}

	// 在线 WSDL：收集主文档及所有递归拉取到的外部 WSDL/XSD
	var mu sync.Mutex
	collected := make([]SOAPSourceFile, 0, 4)
	urlToRel := make(map[string]string)

	recordFile := func(docURL string, relHint string, content []byte) string {
		mu.Lock()
		defer mu.Unlock()
		if existing, ok := urlToRel[docURL]; ok {
			return existing
		}
		rel := relHint
		if rel == "" {
			rel = inferFilenameFromURL(docURL, "application/xml")
		}
		// 确保相对路径唯一，避免 ?xsd=1 等查询参数覆盖主文件
		baseRel := rel
		idx := 1
		used := func(candidate string) bool {
			for _, f := range collected {
				if f.RelativePath == candidate {
					return true
				}
			}
			return false
		}
		for used(rel) {
			ext := path.Ext(baseRel)
			stem := strings.TrimSuffix(baseRel, ext)
			if ext == "" {
				ext = ".xsd"
			}
			rel = fmt.Sprintf("%s_%d%s", stem, idx, ext)
			idx++
		}
		urlToRel[docURL] = rel
		collected = append(collected, SOAPSourceFile{
			RelativePath: rel,
			Content:      string(content),
			ContentHash:  sha256Hex(content),
		})
		return rel
	}

	recordFile(trimmedURL, inferredName, rootBytes)

	httpResolver := func(baseURL string, location string) ([]byte, string, error) {
		if baseURL == "" {
			baseURL = trimmedURL
		}
		baseParsed, err := url.Parse(baseURL)
		if err != nil {
			return nil, "", err
		}
		locParsed, err := url.Parse(strings.TrimSpace(location))
		if err != nil {
			return nil, "", err
		}
		resolved := baseParsed.ResolveReference(locParsed).String()
		raw, _, err := fetchURL(resolved)
		if err != nil {
			return nil, "", err
		}
		hint := inferFilenameFromURL(resolved, "application/xml")
		recordFile(resolved, hint, raw)
		return raw, resolved, nil
	}

	ops, err := parseWSDLDocument(rootBytes, trimmedURL, httpResolver)
	if err != nil {
		return nil, "", nil, nil, "", fmt.Errorf("failed to parse remote WSDL: %w", err)
	}

	return ops, "wsdl_url", collected, rootBytes, inferredName, nil
}

// parseSOAPZip 解压包含 WSDL 与外部 XSD 的 ZIP 压缩包并解析全部 SOAP 操作
func parseSOAPZip(data []byte) ([]ParsedOperation, string, []SOAPSourceFile, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", nil, err
	}

	fileMap := make(map[string][]byte)
	baseNameMap := make(map[string]string)
	var sourceFiles []SOAPSourceFile
	var wsdlPaths []string

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		normPath := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if strings.HasPrefix(normPath, "__MACOSX/") || strings.HasPrefix(path.Base(normPath), "._") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, "", nil, err
		}
		content, readErr := io.ReadAll(rc)
		rc.Close()
		if readErr != nil {
			return nil, "", nil, readErr
		}

		lowerPath := strings.ToLower(normPath)
		if strings.HasSuffix(lowerPath, ".wsdl") || strings.HasSuffix(lowerPath, ".xsd") ||
			strings.HasSuffix(lowerPath, ".xml") || strings.HasSuffix(lowerPath, ".json") {
			fileMap[normPath] = content
			if _, exists := baseNameMap[path.Base(normPath)]; !exists {
				baseNameMap[path.Base(normPath)] = normPath
			}
			sourceFiles = append(sourceFiles, SOAPSourceFile{
				RelativePath: normPath,
				Content:      string(content),
				ContentHash:  sha256Hex(content),
			})

			rootLocal := detectXMLRootLocalName(content)
			if strings.HasSuffix(lowerPath, ".wsdl") || rootLocal == "definitions" || rootLocal == "description" {
				wsdlPaths = append(wsdlPaths, normPath)
			}
		}
	}

	if len(sourceFiles) == 0 {
		return nil, "", nil, fmt.Errorf("no WSDL, XSD, XML, or JSON files found in ZIP archive")
	}

	sort.Slice(sourceFiles, func(i, j int) bool {
		return sourceFiles[i].RelativePath < sourceFiles[j].RelativePath
	})
	sort.Strings(wsdlPaths)

	// 若 ZIP 内无标准 WSDL，尝试兜底解析 SoapUI XML 或 Apifox JSON
	if len(wsdlPaths) == 0 {
		for _, sf := range sourceFiles {
			lower := strings.ToLower(sf.RelativePath)
			if strings.HasSuffix(lower, ".json") && strings.Contains(sf.Content, `"apiCollection"`) {
				ops, err := ParseApifoxSOAPJSON([]byte(sf.Content))
				if err == nil && len(ops) > 0 {
					return ops, "wsdl_zip", sourceFiles, nil
				}
			}
			if strings.Contains(sf.Content, "<con:soapui-project") || strings.Contains(sf.Content, "<soapui-project") {
				ops, err := ParseSoapUISOAPXML([]byte(sf.Content))
				if err == nil && len(ops) > 0 {
					return ops, "wsdl_zip", sourceFiles, nil
				}
			}
		}
		return nil, "", nil, fmt.Errorf("no WSDL definitions found in ZIP archive")
	}

	zipResolver := func(basePath string, location string) ([]byte, string, error) {
		candidate := resolveZIPRelativePath(basePath, location)
		if raw, ok := fileMap[candidate]; ok {
			return raw, candidate, nil
		}
		// 退化按 basename 匹配，兼容部分 WSDL 仅写文件名的情况
		base := path.Base(strings.ReplaceAll(location, "\\", "/"))
		if matchedPath, ok := baseNameMap[base]; ok {
			return fileMap[matchedPath], matchedPath, nil
		}
		return nil, "", fmt.Errorf("referenced schema %q not found in ZIP", location)
	}

	var allOps []ParsedOperation
	seen := make(map[string]bool)
	for _, wp := range wsdlPaths {
		ops, err := parseWSDLDocument(fileMap[wp], wp, zipResolver)
		if err != nil {
			continue
		}
		for _, op := range ops {
			key := op.ServiceName + "|" + op.EndpointPath + "|" + op.OperationName + "|" + op.SOAPVersion
			if !seen[key] {
				seen[key] = true
				allOps = append(allOps, op)
			}
		}
	}

	if len(allOps) == 0 {
		return nil, "", nil, fmt.Errorf("failed to extract any SOAP operations from WSDL files in ZIP")
	}

	return allOps, "wsdl_zip", sourceFiles, nil
}

// --- Apifox SOAP JSON 解析器 ---

type apifoxSOAPExport struct {
	Info          apifoxSOAPInfo       `json:"info"`
	APICollection []apifoxSOAPTreeItem `json:"apiCollection"`
}

type apifoxSOAPInfo struct {
	Name string `json:"name"`
}

type apifoxSOAPTreeItem struct {
	Name  string               `json:"name"`
	Items []apifoxSOAPTreeItem `json:"items"`
	API   *apifoxSOAPAPI       `json:"api"`
}

type apifoxSOAPAPI struct {
	Method      string                 `json:"method"`
	Path        string                 `json:"path"`
	OperationID string                 `json:"operationId"`
	Parameters  apifoxSOAPParameters   `json:"parameters"`
	RequestBody apifoxSOAPRequestBody  `json:"requestBody"`
	Cases       []apifoxSOAPCase       `json:"cases"`
}

type apifoxSOAPParameters struct {
	Header []apifoxSOAPHeader `json:"header"`
}

type apifoxSOAPHeader struct {
	Name    string `json:"name"`
	Example string `json:"example"`
}

type apifoxSOAPRequestBody struct {
	Type     string                   `json:"type"`
	Example  string                   `json:"example"`
	Examples []apifoxSOAPBodyExample  `json:"examples"`
}

type apifoxSOAPBodyExample struct {
	Value string `json:"value"`
}

type apifoxSOAPCaseHeader struct {
	Name        string `json:"name"`
	RelatedName string `json:"relatedName"`
	Value       string `json:"value"`
	Enable      *bool  `json:"enable"`
	IsDelete    bool   `json:"isDelete"`
}

type apifoxSOAPCase struct {
	Name       string `json:"name"`
	Parameters struct {
		Header []apifoxSOAPCaseHeader `json:"header"`
	} `json:"parameters"`
	RequestBody struct {
		Data string `json:"data"`
	} `json:"requestBody"`
}

// ParseApifoxSOAPJSON 解析 Apifox 导出的项目 JSON 中的 SOAP 接口
func ParseApifoxSOAPJSON(data []byte) ([]ParsedOperation, error) {
	var exp apifoxSOAPExport
	if err := json.Unmarshal(data, &exp); err != nil {
		return nil, err
	}

	var ops []ParsedOperation
	var traverse func(items []apifoxSOAPTreeItem, folder string)
	traverse = func(items []apifoxSOAPTreeItem, folder string) {
		for _, item := range items {
			if item.API != nil {
				api := item.API

				// 提取 XML 请求示例：优先 requestBody.examples[0].value -> requestBody.example -> cases[0].requestBody.data
				tmpl := ""
				for _, ex := range api.RequestBody.Examples {
					if strings.TrimSpace(ex.Value) != "" {
						tmpl = ex.Value
						break
					}
				}
				if strings.TrimSpace(tmpl) == "" && strings.TrimSpace(api.RequestBody.Example) != "" {
					tmpl = api.RequestBody.Example
				}
				if strings.TrimSpace(tmpl) == "" {
					for _, c := range api.Cases {
						if strings.TrimSpace(c.RequestBody.Data) != "" {
							tmpl = c.RequestBody.Data
							break
						}
					}
				}

				// 提取 Header 中的 SOAPAction 与 Content-Type
				var soapAction, contentType string
				for _, h := range api.Parameters.Header {
					if strings.EqualFold(h.Name, "SOAPAction") && soapAction == "" {
						soapAction = strings.Trim(strings.TrimSpace(h.Example), `"`)
					} else if strings.EqualFold(h.Name, "Content-Type") && contentType == "" {
						contentType = strings.TrimSpace(h.Example)
					}
				}

				soapVer := VersionSOAP11
				if strings.Contains(strings.ToLower(contentType), "soap+xml") ||
					strings.Contains(strings.ToLower(api.RequestBody.Type), "soap+xml") ||
					strings.Contains(tmpl, SOAP12EnvelopeNS) {
					soapVer = VersionSOAP12
				}

				opName := strings.TrimSpace(item.Name)
				if opName == "" {
					opName = extractBodyOperationName(tmpl)
				}
				if opName == "" {
					opName = strings.TrimSpace(api.OperationID)
				}
				if opName == "" {
					opName = "SOAPOperation"
				}

				endpointPath := strings.TrimSpace(api.Path)
				if endpointPath == "" {
					endpointPath = "/"
				} else if !strings.HasPrefix(endpointPath, "/") && !strings.HasPrefix(endpointPath, "http") {
					endpointPath = "/" + endpointPath
				}

				svcName := strings.TrimSpace(folder)
				if svcName == "" {
					svcName = strings.TrimSpace(exp.Info.Name)
				}
				if svcName == "" {
					svcName = "ApifoxSOAP"
				}

				if strings.TrimSpace(tmpl) == "" {
					tmpl = BuildDefaultEnvelope(soapVer, opName, "")
				}

				if contentType == "" {
					contentType = DefaultContentType(soapVer)
				}

				// 提取 Apifox 接口下的全部测试用例作为预设请求样例
				var examples []ParsedExample
				usedExNames := make(map[string]int)
				for idx, c := range api.Cases {
					bodyData := strings.TrimSpace(c.RequestBody.Data)
					if bodyData == "" {
						continue
					}
					exName := strings.TrimSpace(c.Name)
					if exName == "" {
						exName = fmt.Sprintf("Case %d", idx+1)
					}
					if cnt, exists := usedExNames[exName]; exists {
						usedExNames[exName] = cnt + 1
						exName = fmt.Sprintf("%s (%d)", exName, cnt+1)
					} else {
						usedExNames[exName] = 1
					}

					hdrMap := make(map[string]string)
					for _, h := range c.Parameters.Header {
						if h.IsDelete || (h.Enable != nil && !*h.Enable) {
							continue
						}
						k := strings.TrimSpace(h.Name)
						if k == "" {
							k = strings.TrimSpace(h.RelatedName)
						}
						if k != "" {
							hdrMap[k] = h.Value
						}
					}
					metaJSON := "{}"
					if len(hdrMap) > 0 {
						if b, err := json.Marshal(hdrMap); err == nil {
							metaJSON = string(b)
						}
					}

					examples = append(examples, ParsedExample{
						Name:         exName,
						RequestBody:  bodyData,
						MetadataJSON: metaJSON,
					})
				}

				ops = append(ops, ParsedOperation{
					ServiceName:     svcName,
					EndpointPath:    endpointPath,
					OperationName:   opName,
					SOAPVersion:     soapVer,
					SOAPAction:      soapAction,
					RequestTemplate: tmpl,
					ContentType:     contentType,
					Examples:        examples,
				})
			}

			if len(item.Items) > 0 {
				nextFolder := folder
				if item.Name != "" && item.Name != "根目录" {
					if nextFolder == "" {
						nextFolder = item.Name
					} else {
						nextFolder = nextFolder + "/" + item.Name
					}
				}
				traverse(item.Items, nextFolder)
			}
		}
	}

	traverse(exp.APICollection, "")
	if len(ops) == 0 {
		return nil, fmt.Errorf("no SOAP operations found in Apifox JSON")
	}
	return ops, nil
}

// --- SoapUI SOAP XML 解析器 ---

type soapUIProject struct {
	XMLName    xml.Name          `xml:"soapui-project"`
	Name       string            `xml:"name,attr"`
	Interfaces []soapUIInterface `xml:"interface"`
}

type soapUIInterface struct {
	Name        string             `xml:"name,attr"`
	Type        string             `xml:"type,attr"`
	XSIType     string             `xml:"http://www.w3.org/2001/XMLSchema-instance type,attr"`
	SOAPVersion string             `xml:"soapVersion,attr"`
	Endpoints   []string           `xml:"endpoints>endpoint"`
	Operations  []soapUIOperation  `xml:"operation"`
}

type soapUIOperation struct {
	Name     string          `xml:"name,attr"`
	Action   string          `xml:"action,attr"`
	Calls    []soapUICall    `xml:"call"`
	Requests []soapUIRequest `xml:"request"`
}

type soapUICall struct {
	Name     string `xml:"name,attr"`
	Endpoint string `xml:"endpoint"`
	Request  string `xml:"request"`
}

type soapUIRequest struct {
	Name string `xml:"name,attr"`
	Body string `xml:",chardata"`
}

// ParseSoapUISOAPXML 解析 SoapUI 导出的 SOAP XML 项目配置
func ParseSoapUISOAPXML(data []byte) ([]ParsedOperation, error) {
	var proj soapUIProject
	if err := xml.Unmarshal(data, &proj); err != nil {
		return nil, err
	}

	var ops []ParsedOperation
	for _, inf := range proj.Interfaces {
		// 跳过纯 REST 接口
		if strings.EqualFold(inf.Type, "rest") && len(inf.Operations) == 0 {
			continue
		}
		isSOAP := strings.EqualFold(inf.Type, "wsdl") ||
			strings.Contains(strings.ToLower(inf.XSIType), "wsdlinterface") ||
			len(inf.Operations) > 0
		if !isSOAP {
			continue
		}

		defaultVer := VersionSOAP11
		if strings.Contains(inf.SOAPVersion, "1_2") || strings.Contains(inf.SOAPVersion, "1.2") {
			defaultVer = VersionSOAP12
		}

		defaultEndpointURL := ""
		if len(inf.Endpoints) > 0 {
			defaultEndpointURL = strings.TrimSpace(inf.Endpoints[0])
		}

		svcName := strings.TrimSpace(inf.Name)
		if svcName == "" {
			svcName = strings.TrimSpace(proj.Name)
		}
		if svcName == "" {
			svcName = "SoapUIService"
		}

		for _, op := range inf.Operations {
			var tmpl string
			var callEndpoint string
			var examples []ParsedExample
			usedExNames := make(map[string]int)

			for idx, c := range op.Calls {
				callReq := strings.TrimSpace(c.Request)
				if callReq != "" {
					if tmpl == "" {
						tmpl = callReq
					}
					exName := strings.TrimSpace(c.Name)
					if exName == "" {
						exName = fmt.Sprintf("Request %d", idx+1)
					}
					if cnt, exists := usedExNames[exName]; exists {
						usedExNames[exName] = cnt + 1
						exName = fmt.Sprintf("%s (%d)", exName, cnt+1)
					} else {
						usedExNames[exName] = 1
					}
					examples = append(examples, ParsedExample{
						Name:         exName,
						RequestBody:  callReq,
						MetadataJSON: "{}",
					})
				}
				if strings.TrimSpace(c.Endpoint) != "" && callEndpoint == "" {
					callEndpoint = strings.TrimSpace(c.Endpoint)
				}
			}
			if tmpl == "" {
				for _, r := range op.Requests {
					if strings.TrimSpace(r.Body) != "" {
						tmpl = strings.TrimSpace(r.Body)
						break
					}
				}
			}

			endpointURL := callEndpoint
			if endpointURL == "" {
				endpointURL = defaultEndpointURL
			}
			endpointPath := extractEndpointPath(endpointURL)

			soapVer := defaultVer
			if strings.Contains(tmpl, SOAP12EnvelopeNS) {
				soapVer = VersionSOAP12
			} else if strings.Contains(tmpl, SOAP11EnvelopeNS) && defaultVer != VersionSOAP12 {
				soapVer = VersionSOAP11
			}

			if tmpl == "" {
				tmpl = BuildDefaultEnvelope(soapVer, op.Name, "")
			}

			ops = append(ops, ParsedOperation{
				ServiceName:     svcName,
				EndpointPath:    endpointPath,
				EndpointURL:     endpointURL,
				OperationName:   op.Name,
				SOAPVersion:     soapVer,
				SOAPAction:      strings.TrimSpace(op.Action),
				RequestTemplate: tmpl,
				ContentType:     DefaultContentType(soapVer),
				Examples:        examples,
			})
		}
	}

	if len(ops) == 0 {
		return nil, fmt.Errorf("no SOAP operations found in SoapUI XML")
	}
	return ops, nil
}

// extractBodyOperationName 从 SOAP Envelope <Body> 中提取第一个子元素的局部名
func extractBodyOperationName(xmlStr string) string {
	trimmed := strings.TrimSpace(xmlStr)
	if trimmed == "" || !strings.HasPrefix(trimmed, "<") {
		return ""
	}
	dec := xml.NewDecoder(strings.NewReader(trimmed))
	inBody := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok {
			if inBody {
				return se.Name.Local
			}
			if strings.EqualFold(se.Name.Local, "Body") {
				inBody = true
			}
		}
	}
}

func inferFilenameFromURL(rawURL string, contentType string) string {
	parsed, err := url.Parse(rawURL)
	base := ""
	if err == nil {
		base = path.Base(parsed.Path)
	}
	if base == "" || base == "/" || base == "." {
		base = "service"
	}
	if !strings.Contains(base, ".") {
		lowerCT := strings.ToLower(contentType)
		switch {
		case strings.Contains(lowerCT, "zip"):
			base += ".zip"
		case strings.Contains(lowerCT, "json"):
			base += ".json"
		default:
			if strings.Contains(strings.ToLower(rawURL), "wsdl") {
				base += ".wsdl"
			} else {
				base += ".xml"
			}
		}
	}
	return base
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
