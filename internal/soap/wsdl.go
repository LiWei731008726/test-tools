package soap

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"strings"
)

const (
	maxImportDepth   = 16
	maxXSDExpandDepth = 8
)

// SchemaResolver 用于按 location/schemaLocation 解析外部 WSDL 或 XSD 文件
// 返回值为：(文件字节内容, 规范化后的相对路径或完整URL, 错误)
type SchemaResolver func(basePath string, location string) ([]byte, string, error)

// wsdlDefinitions 对应 WSDL 1.1 <definitions> 根元素
type wsdlDefinitions struct {
	XMLName         xml.Name       `xml:"definitions"`
	Name            string         `xml:"name,attr"`
	TargetNamespace string         `xml:"targetNamespace,attr"`
	Imports         []wsdlImport   `xml:"import"`
	Types           []wsdlTypes    `xml:"types"`
	Messages        []wsdlMessage  `xml:"message"`
	PortTypes       []wsdlPortType `xml:"portType"`
	Bindings        []wsdlBinding  `xml:"binding"`
	Services        []wsdlService  `xml:"service"`
}

type wsdlImport struct {
	Namespace string `xml:"namespace,attr"`
	Location  string `xml:"location,attr"`
}

type wsdlTypes struct {
	Schemas []xsdSchema `xml:"schema"`
}

type wsdlMessage struct {
	Name  string     `xml:"name,attr"`
	Parts []wsdlPart `xml:"part"`
}

type wsdlPart struct {
	Name    string `xml:"name,attr"`
	Element string `xml:"element,attr"`
	Type    string `xml:"type,attr"`
}

type wsdlPortType struct {
	Name       string          `xml:"name,attr"`
	Operations []wsdlOperation `xml:"operation"`
}

type wsdlOperation struct {
	Name   string       `xml:"name,attr"`
	Input  *wsdlParam   `xml:"input"`
	Output *wsdlParam   `xml:"output"`
}

type wsdlParam struct {
	Name    string `xml:"name,attr"`
	Message string `xml:"message,attr"`
}

type wsdlBinding struct {
	Name       string                 `xml:"name,attr"`
	Type       string                 `xml:"type,attr"`
	Operations []wsdlBindingOperation `xml:"operation"`
	RawInner   []byte                 `xml:",innerxml"`
}

type wsdlBindingOperation struct {
	Name     string `xml:"name,attr"`
	RawInner []byte `xml:",innerxml"`
}

type wsdlService struct {
	Name  string     `xml:"name,attr"`
	Ports []wsdlPort `xml:"port"`
}

type wsdlPort struct {
	Name     string `xml:"name,attr"`
	Binding  string `xml:"binding,attr"`
	RawInner []byte `xml:",innerxml"`
}

// --- WSDL 2.0 基础结构 ---

type wsdl2Description struct {
	XMLName         xml.Name         `xml:"description"`
	TargetNamespace string           `xml:"targetNamespace,attr"`
	Types           []wsdlTypes      `xml:"types"`
	Interfaces      []wsdl2Interface `xml:"interface"`
	Bindings        []wsdl2Binding   `xml:"binding"`
	Services        []wsdl2Service   `xml:"service"`
}

type wsdl2Interface struct {
	Name       string           `xml:"name,attr"`
	Operations []wsdl2Operation `xml:"operation"`
}

type wsdl2Operation struct {
	Name  string       `xml:"name,attr"`
	Input []wsdl2Input `xml:"input"`
}

type wsdl2Input struct {
	Element string `xml:"element,attr"`
}

type wsdl2Binding struct {
	Name       string                  `xml:"name,attr"`
	Interface  string                  `xml:"interface,attr"`
	Type       string                  `xml:"type,attr"`
	Version    string                  `xml:"version,attr"`
	Operations []wsdl2BindingOperation `xml:"operation"`
}

type wsdl2BindingOperation struct {
	Ref    string `xml:"ref,attr"`
	Action string `xml:"action,attr"`
}

type wsdl2Service struct {
	Name      string          `xml:"name,attr"`
	Interface string          `xml:"interface,attr"`
	Endpoints []wsdl2Endpoint `xml:"endpoint"`
}

type wsdl2Endpoint struct {
	Name    string `xml:"name,attr"`
	Binding string `xml:"binding,attr"`
	Address string `xml:"address,attr"`
}

// --- XSD Schema 结构 ---

type xsdSchema struct {
	TargetNamespace string           `xml:"targetNamespace,attr"`
	Imports         []xsdImport      `xml:"import"`
	Includes        []xsdInclude     `xml:"include"`
	Elements        []xsdElement     `xml:"element"`
	ComplexTypes    []xsdComplexType `xml:"complexType"`
	SimpleTypes     []xsdSimpleType  `xml:"simpleType"`
}

type xsdImport struct {
	Namespace      string `xml:"namespace,attr"`
	SchemaLocation string `xml:"schemaLocation,attr"`
}

type xsdInclude struct {
	SchemaLocation string `xml:"schemaLocation,attr"`
}

type xsdElement struct {
	Name        string          `xml:"name,attr"`
	Ref         string          `xml:"ref,attr"`
	Type        string          `xml:"type,attr"`
	MaxOccurs   string          `xml:"maxOccurs,attr"`
	ComplexType *xsdComplexType `xml:"complexType"`
	SimpleType  *xsdSimpleType  `xml:"simpleType"`
}

type xsdComplexType struct {
	Name           string             `xml:"name,attr"`
	Sequence       *xsdGroup          `xml:"sequence"`
	All            *xsdGroup          `xml:"all"`
	Choice         *xsdGroup          `xml:"choice"`
	ComplexContent *xsdComplexContent `xml:"complexContent"`
	SimpleContent  *xsdSimpleContent  `xml:"simpleContent"`
}

type xsdGroup struct {
	Elements []xsdElement `xml:"element"`
	Sequence *xsdGroup    `xml:"sequence"`
	Choice   *xsdGroup    `xml:"choice"`
}

type xsdComplexContent struct {
	Extension   *xsdExtension `xml:"extension"`
	Restriction *xsdExtension `xml:"restriction"`
}

type xsdSimpleContent struct {
	Extension   *xsdExtension `xml:"extension"`
	Restriction *xsdExtension `xml:"restriction"`
}

type xsdExtension struct {
	Base     string    `xml:"base,attr"`
	Sequence *xsdGroup `xml:"sequence"`
	All      *xsdGroup `xml:"all"`
	Choice   *xsdGroup `xml:"choice"`
}

type xsdSimpleType struct {
	Name        string          `xml:"name,attr"`
	Restriction *xsdRestriction `xml:"restriction"`
}

type xsdRestriction struct {
	Base         string            `xml:"base,attr"`
	Enumerations []xsdEnumeration  `xml:"enumeration"`
}

type xsdEnumeration struct {
	Value string `xml:"value,attr"`
}

// schemaRegistry 汇总所有加载的 XSD 元素与类型定义
type schemaRegistry struct {
	elements     map[string]xsdElement     // key: localName 或 ns|localName
	complexTypes map[string]xsdComplexType // key: localName 或 ns|localName
	simpleTypes  map[string]xsdSimpleType  // key: localName 或 ns|localName
}

func newSchemaRegistry() *schemaRegistry {
	return &schemaRegistry{
		elements:     make(map[string]xsdElement),
		complexTypes: make(map[string]xsdComplexType),
		simpleTypes:  make(map[string]xsdSimpleType),
	}
}

func (r *schemaRegistry) registerSchema(s xsdSchema, fallbackNS string) {
	ns := strings.TrimSpace(s.TargetNamespace)
	if ns == "" {
		ns = fallbackNS
	}
	for _, el := range s.Elements {
		if el.Name != "" {
			r.elements[el.Name] = el
			if ns != "" {
				r.elements[ns+"|"+el.Name] = el
			}
		}
	}
	for _, ct := range s.ComplexTypes {
		if ct.Name != "" {
			r.complexTypes[ct.Name] = ct
			if ns != "" {
				r.complexTypes[ns+"|"+ct.Name] = ct
			}
		}
	}
	for _, st := range s.SimpleTypes {
		if st.Name != "" {
			r.simpleTypes[st.Name] = st
			if ns != "" {
				r.simpleTypes[ns+"|"+st.Name] = st
			}
		}
	}
}

// parseWSDLDocument 解析单个 WSDL（1.1 或 2.0）并递归解析引用的 WSDL/XSD
func parseWSDLDocument(
	data []byte,
	docPath string,
	resolver SchemaResolver,
) ([]ParsedOperation, error) {
	// 先探测根元素是 definitions (WSDL 1.1) 还是 description (WSDL 2.0)
	rootLocal := detectXMLRootLocalName(data)
	if rootLocal == "description" {
		return parseWSDL2Document(data, docPath, resolver)
	}
	if rootLocal != "definitions" {
		return nil, fmt.Errorf("xml root element <%s> is not a valid WSDL <definitions> or <description>", rootLocal)
	}

	visited := make(map[string]bool)
	if docPath != "" {
		visited[docPath] = true
	}

	reg := newSchemaRegistry()
	messages := make(map[string]wsdlMessage)
	portTypes := make(map[string]wsdlPortType)
	bindings := make(map[string]wsdlBinding)
	var services []wsdlService
	var primaryTNS string

	var collectWSDL func(raw []byte, curPath string, depth int) error
	collectWSDL = func(raw []byte, curPath string, depth int) error {
		if depth > maxImportDepth {
			return fmt.Errorf("wsdl import depth exceeded limit (%d)", maxImportDepth)
		}
		var def wsdlDefinitions
		if err := xml.Unmarshal(raw, &def); err != nil {
			return fmt.Errorf("failed to unmarshal wsdl %s: %w", curPath, err)
		}
		if primaryTNS == "" {
			primaryTNS = strings.TrimSpace(def.TargetNamespace)
		}

		for _, t := range def.Types {
			for _, sc := range t.Schemas {
				reg.registerSchema(sc, def.TargetNamespace)
				if err := resolveExternalSchemas(sc, curPath, resolver, visited, reg, depth+1); err != nil {
					return err
				}
			}
		}

		for _, msg := range def.Messages {
			if msg.Name != "" {
				messages[msg.Name] = msg
			}
		}
		for _, pt := range def.PortTypes {
			if pt.Name != "" {
				portTypes[pt.Name] = pt
			}
		}
		for _, b := range def.Bindings {
			if b.Name != "" {
				bindings[b.Name] = b
			}
		}
		services = append(services, def.Services...)

		for _, imp := range def.Imports {
			loc := strings.TrimSpace(imp.Location)
			if loc == "" || resolver == nil {
				continue
			}
			impBytes, resolvedPath, err := resolver(curPath, loc)
			if err != nil {
				// 外部 import 不可达时不直接中断整个主文档，仅跳过或继续
				continue
			}
			if visited[resolvedPath] {
				continue
			}
			visited[resolvedPath] = true

			impRoot := detectXMLRootLocalName(impBytes)
			if impRoot == "schema" {
				var sc xsdSchema
				if err := xml.Unmarshal(impBytes, &sc); err == nil {
					reg.registerSchema(sc, imp.Namespace)
					_ = resolveExternalSchemas(sc, resolvedPath, resolver, visited, reg, depth+1)
				}
			} else if impRoot == "definitions" {
				_ = collectWSDL(impBytes, resolvedPath, depth+1)
			}
		}
		return nil
	}

	if err := collectWSDL(data, docPath, 0); err != nil {
		return nil, err
	}

	var ops []ParsedOperation
	seenKeys := make(map[string]bool)

	// 1. 优先从 <service>/<port> 展开（可获得准确的 endpoint 与绑定版本）
	for _, svc := range services {
		for _, port := range svc.Ports {
			bindingName := stripQNamePrefix(port.Binding)
			b, ok := bindings[bindingName]
			if !ok {
				continue
			}
			soapVer, style, transportOK := detectBindingSOAPInfo(b)
			if !transportOK && len(b.Operations) == 0 {
				continue
			}
			endpointURL := extractPortAddress(port.RawInner)
			endpointPath := extractEndpointPath(endpointURL)

			ptName := stripQNamePrefix(b.Type)
			pt, hasPT := portTypes[ptName]

			svcGroup := svc.Name
			if svcGroup == "" {
				svcGroup = port.Name
			}
			if svcGroup == "" {
				svcGroup = "SOAPService"
			}

			// 遍历 binding 中的 operation
			if len(b.Operations) > 0 {
				for _, bop := range b.Operations {
					opName := bop.Name
					soapAction := extractSOAPAction(bop.RawInner)
					var inputMsg wsdlMessage
					var hasInput bool
					if hasPT {
						for _, ptOp := range pt.Operations {
							if ptOp.Name == opName && ptOp.Input != nil {
								msgName := stripQNamePrefix(ptOp.Input.Message)
								inputMsg, hasInput = messages[msgName]
								break
							}
						}
					}

					tmpl := buildOperationRequestTemplate(soapVer, style, opName, primaryTNS, inputMsg, hasInput, reg)
					key := svcGroup + "|" + endpointPath + "|" + opName + "|" + soapVer
					if seenKeys[key] {
						continue
					}
					seenKeys[key] = true

					ops = append(ops, ParsedOperation{
						ServiceName:     svcGroup,
						EndpointPath:    endpointPath,
						EndpointURL:     endpointURL,
						OperationName:   opName,
						SOAPVersion:     soapVer,
						SOAPAction:      soapAction,
						Namespace:       primaryTNS,
						RequestTemplate: tmpl,
						ContentType:     DefaultContentType(soapVer),
					})
				}
			} else if hasPT {
				for _, ptOp := range pt.Operations {
					var inputMsg wsdlMessage
					var hasInput bool
					if ptOp.Input != nil {
						inputMsg, hasInput = messages[stripQNamePrefix(ptOp.Input.Message)]
					}
					tmpl := buildOperationRequestTemplate(soapVer, style, ptOp.Name, primaryTNS, inputMsg, hasInput, reg)
					ops = append(ops, ParsedOperation{
						ServiceName:     svcGroup,
						EndpointPath:    endpointPath,
						EndpointURL:     endpointURL,
						OperationName:   ptOp.Name,
						SOAPVersion:     soapVer,
						Namespace:       primaryTNS,
						RequestTemplate: tmpl,
						ContentType:     DefaultContentType(soapVer),
					})
				}
			}
		}
	}

	// 2. 若 WSDL 未定义 <service>（抽象 WSDL），回退到 <binding> 或 <portType>
	if len(ops) == 0 {
		for _, b := range bindings {
			soapVer, style, _ := detectBindingSOAPInfo(b)
			pt := portTypes[stripQNamePrefix(b.Type)]
			svcGroup := b.Name
			if svcGroup == "" {
				svcGroup = "SOAPService"
			}
			for _, bop := range b.Operations {
				soapAction := extractSOAPAction(bop.RawInner)
				var inputMsg wsdlMessage
				var hasInput bool
				for _, ptOp := range pt.Operations {
					if ptOp.Name == bop.Name && ptOp.Input != nil {
						inputMsg, hasInput = messages[stripQNamePrefix(ptOp.Input.Message)]
						break
					}
				}
				tmpl := buildOperationRequestTemplate(soapVer, style, bop.Name, primaryTNS, inputMsg, hasInput, reg)
				ops = append(ops, ParsedOperation{
					ServiceName:     svcGroup,
					EndpointPath:    "/",
					OperationName:   bop.Name,
					SOAPVersion:     soapVer,
					SOAPAction:      soapAction,
					Namespace:       primaryTNS,
					RequestTemplate: tmpl,
					ContentType:     DefaultContentType(soapVer),
				})
			}
		}
	}

	if len(ops) == 0 {
		for _, pt := range portTypes {
			svcGroup := pt.Name
			if svcGroup == "" {
				svcGroup = "SOAPService"
			}
			for _, ptOp := range pt.Operations {
				var inputMsg wsdlMessage
				var hasInput bool
				if ptOp.Input != nil {
					inputMsg, hasInput = messages[stripQNamePrefix(ptOp.Input.Message)]
				}
				tmpl := buildOperationRequestTemplate(VersionSOAP11, "document", ptOp.Name, primaryTNS, inputMsg, hasInput, reg)
				ops = append(ops, ParsedOperation{
					ServiceName:     svcGroup,
					EndpointPath:    "/",
					OperationName:   ptOp.Name,
					SOAPVersion:     VersionSOAP11,
					Namespace:       primaryTNS,
					RequestTemplate: tmpl,
					ContentType:     DefaultContentType(VersionSOAP11),
				})
			}
		}
	}

	if len(ops) == 0 {
		return nil, fmt.Errorf("no SOAP operations found in WSDL document")
	}
	return ops, nil
}

// parseWSDL2Document 解析 WSDL 2.0 <description> 文档
func parseWSDL2Document(data []byte, docPath string, resolver SchemaResolver) ([]ParsedOperation, error) {
	var desc wsdl2Description
	if err := xml.Unmarshal(data, &desc); err != nil {
		return nil, fmt.Errorf("failed to unmarshal wsdl 2.0 %s: %w", docPath, err)
	}

	reg := newSchemaRegistry()
	visited := map[string]bool{}
	if docPath != "" {
		visited[docPath] = true
	}
	for _, t := range desc.Types {
		for _, sc := range t.Schemas {
			reg.registerSchema(sc, desc.TargetNamespace)
			_ = resolveExternalSchemas(sc, docPath, resolver, visited, reg, 1)
		}
	}

	ifaces := make(map[string]wsdl2Interface)
	for _, inf := range desc.Interfaces {
		ifaces[inf.Name] = inf
	}
	bindings := make(map[string]wsdl2Binding)
	for _, b := range desc.Bindings {
		bindings[b.Name] = b
	}

	var ops []ParsedOperation
	for _, svc := range desc.Services {
		for _, ep := range svc.Endpoints {
			b, ok := bindings[stripQNamePrefix(ep.Binding)]
			if !ok {
				continue
			}
			soapVer := VersionSOAP11
			if strings.Contains(b.Version, "1.2") || strings.Contains(strings.ToLower(b.Type), "soap") && b.Version == "" {
				// WSDL 2.0 默认 SOAP 绑定为 SOAP 1.2
				soapVer = VersionSOAP12
			}
			inf := ifaces[stripQNamePrefix(b.Interface)]
			if inf.Name == "" {
				inf = ifaces[stripQNamePrefix(svc.Interface)]
			}
			endpointPath := extractEndpointPath(ep.Address)

			actionMap := make(map[string]string)
			for _, bop := range b.Operations {
				actionMap[stripQNamePrefix(bop.Ref)] = bop.Action
			}

			for _, op := range inf.Operations {
				tmpl := BuildDefaultEnvelope(soapVer, op.Name, desc.TargetNamespace)
				if len(op.Input) > 0 && op.Input[0].Element != "" {
					elName := stripQNamePrefix(op.Input[0].Element)
					if el, ok := reg.elements[elName]; ok {
						bodyXML := renderXSDElement(el, desc.TargetNamespace, reg, 0)
						tmpl = wrapEnvelopeWithBody(soapVer, bodyXML)
					}
				}
				svcName := svc.Name
				if svcName == "" {
					svcName = "SOAPService"
				}
				ops = append(ops, ParsedOperation{
					ServiceName:     svcName,
					EndpointPath:    endpointPath,
					EndpointURL:     ep.Address,
					OperationName:   op.Name,
					SOAPVersion:     soapVer,
					SOAPAction:      actionMap[op.Name],
					Namespace:       desc.TargetNamespace,
					RequestTemplate: tmpl,
					ContentType:     DefaultContentType(soapVer),
				})
			}
		}
	}

	if len(ops) == 0 {
		return nil, fmt.Errorf("no SOAP operations found in WSDL 2.0 document")
	}
	return ops, nil
}

// resolveExternalSchemas 递归加载 XSD <import> 和 <include>
func resolveExternalSchemas(
	sc xsdSchema,
	curPath string,
	resolver SchemaResolver,
	visited map[string]bool,
	reg *schemaRegistry,
	depth int,
) error {
	if resolver == nil || depth > maxImportDepth {
		return nil
	}

	var refs []struct {
		loc string
		ns  string
	}
	for _, imp := range sc.Imports {
		if strings.TrimSpace(imp.SchemaLocation) != "" {
			refs = append(refs, struct {
				loc string
				ns  string
			}{loc: strings.TrimSpace(imp.SchemaLocation), ns: strings.TrimSpace(imp.Namespace)})
		}
	}
	for _, inc := range sc.Includes {
		if strings.TrimSpace(inc.SchemaLocation) != "" {
			refs = append(refs, struct {
				loc string
				ns  string
			}{loc: strings.TrimSpace(inc.SchemaLocation), ns: strings.TrimSpace(sc.TargetNamespace)})
		}
	}

	for _, ref := range refs {
		raw, resolvedPath, err := resolver(curPath, ref.loc)
		if err != nil || visited[resolvedPath] {
			continue
		}
		visited[resolvedPath] = true

		var child xsdSchema
		if err := xml.Unmarshal(raw, &child); err == nil {
			reg.registerSchema(child, ref.ns)
			_ = resolveExternalSchemas(child, resolvedPath, resolver, visited, reg, depth+1)
		}
	}
	return nil
}

// buildOperationRequestTemplate 根据 WSDL Message/Part 和 XSD Schema 构建完整 SOAP Envelope 模板
func buildOperationRequestTemplate(
	soapVer string,
	style string,
	opName string,
	targetNS string,
	inputMsg wsdlMessage,
	hasInput bool,
	reg *schemaRegistry,
) string {
	if !hasInput || len(inputMsg.Parts) == 0 {
		return BuildDefaultEnvelope(soapVer, opName, targetNS)
	}

	var bodyParts []string
	isRPC := strings.EqualFold(style, "rpc")

	for _, p := range inputMsg.Parts {
		if p.Element != "" {
			elName := stripQNamePrefix(p.Element)
			if el, ok := reg.elements[elName]; ok {
				bodyParts = append(bodyParts, renderXSDElement(el, targetNS, reg, 0))
			} else {
				nsAttr := ""
				if targetNS != "" {
					nsAttr = fmt.Sprintf(` xmlns="%s"`, escapeXMLAttr(targetNS))
				}
				bodyParts = append(bodyParts, fmt.Sprintf("    <%s%s/>", elName, nsAttr))
			}
		} else if p.Type != "" {
			partName := p.Name
			if partName == "" {
				partName = "arg"
			}
			el := xsdElement{Name: partName, Type: p.Type}
			bodyParts = append(bodyParts, renderXSDElement(el, "", reg, 0))
		}
	}

	if len(bodyParts) == 0 {
		return BuildDefaultEnvelope(soapVer, opName, targetNS)
	}

	bodyContent := strings.Join(bodyParts, "\n")
	if isRPC {
		nsAttr := ""
		if targetNS != "" {
			nsAttr = fmt.Sprintf(` xmlns="%s"`, escapeXMLAttr(targetNS))
		}
		bodyContent = fmt.Sprintf("    <%s%s>\n%s\n    </%s>", opName, nsAttr, indentLines(bodyContent, "  "), opName)
	}

	return wrapEnvelopeWithBody(soapVer, bodyContent)
}

func wrapEnvelopeWithBody(soapVer, bodyContent string) string {
	envNS := SOAP11EnvelopeNS
	if NormalizeSOAPVersion(soapVer) == VersionSOAP12 {
		envNS = SOAP12EnvelopeNS
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<soapenv:Envelope xmlns:soapenv="%s">
  <soapenv:Header/>
  <soapenv:Body>
%s
  </soapenv:Body>
</soapenv:Envelope>`, envNS, bodyContent)
}

// renderXSDElement 递归展开 XSD 元素为示例 XML 片段
func renderXSDElement(el xsdElement, topNS string, reg *schemaRegistry, depth int) string {
	if el.Ref != "" {
		refName := stripQNamePrefix(el.Ref)
		if refEl, ok := reg.elements[refName]; ok {
			el = refEl
		} else {
			el.Name = refName
		}
	}

	name := strings.TrimSpace(el.Name)
	if name == "" {
		name = "item"
	}

	indent := strings.Repeat("  ", depth+2)
	nsAttr := ""
	if depth == 0 && topNS != "" {
		nsAttr = fmt.Sprintf(` xmlns="%s"`, escapeXMLAttr(topNS))
	}

	if depth >= maxXSDExpandDepth {
		return fmt.Sprintf("%s<%s%s>?</%s>", indent, name, nsAttr, name)
	}

	// 1. 内联 complexType
	if el.ComplexType != nil {
		children := collectComplexTypeChildren(*el.ComplexType, reg)
		if len(children) == 0 {
			return fmt.Sprintf("%s<%s%s/>", indent, name, nsAttr)
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("%s<%s%s>\n", indent, name, nsAttr))
		for _, ch := range children {
			sb.WriteString(renderXSDElement(ch, "", reg, depth+1))
			sb.WriteByte('\n')
		}
		sb.WriteString(fmt.Sprintf("%s</%s>", indent, name))
		return sb.String()
	}

	// 2. 内联 simpleType
	if el.SimpleType != nil {
		sample := sampleValueForSimpleType(*el.SimpleType)
		return fmt.Sprintf("%s<%s%s>%s</%s>", indent, name, nsAttr, sample, name)
	}

	// 3. 引用命名类型
	typeLocal := stripQNamePrefix(el.Type)
	if typeLocal != "" {
		if ct, ok := reg.complexTypes[typeLocal]; ok {
			children := collectComplexTypeChildren(ct, reg)
			if len(children) == 0 {
				return fmt.Sprintf("%s<%s%s/>", indent, name, nsAttr)
			}
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("%s<%s%s>\n", indent, name, nsAttr))
			for _, ch := range children {
				sb.WriteString(renderXSDElement(ch, "", reg, depth+1))
				sb.WriteByte('\n')
			}
			sb.WriteString(fmt.Sprintf("%s</%s>", indent, name))
			return sb.String()
		}
		if st, ok := reg.simpleTypes[typeLocal]; ok {
			sample := sampleValueForSimpleType(st)
			return fmt.Sprintf("%s<%s%s>%s</%s>", indent, name, nsAttr, sample, name)
		}
		sample := sampleValueForBuiltinXSD(typeLocal)
		return fmt.Sprintf("%s<%s%s>%s</%s>", indent, name, nsAttr, sample, name)
	}

	return fmt.Sprintf("%s<%s%s>?</%s>", indent, name, nsAttr, name)
}

func collectComplexTypeChildren(ct xsdComplexType, reg *schemaRegistry) []xsdElement {
	var result []xsdElement
	if ct.ComplexContent != nil {
		if ct.ComplexContent.Extension != nil {
			ext := ct.ComplexContent.Extension
			if baseCT, ok := reg.complexTypes[stripQNamePrefix(ext.Base)]; ok {
				result = append(result, collectComplexTypeChildren(baseCT, reg)...)
			}
			result = append(result, collectGroupElements(ext.Sequence)...)
			result = append(result, collectGroupElements(ext.All)...)
			result = append(result, collectGroupElements(ext.Choice)...)
		} else if ct.ComplexContent.Restriction != nil {
			res := ct.ComplexContent.Restriction
			result = append(result, collectGroupElements(res.Sequence)...)
			result = append(result, collectGroupElements(res.All)...)
			result = append(result, collectGroupElements(res.Choice)...)
		}
	}
	result = append(result, collectGroupElements(ct.Sequence)...)
	result = append(result, collectGroupElements(ct.All)...)
	result = append(result, collectGroupElements(ct.Choice)...)
	return result
}

func collectGroupElements(g *xsdGroup) []xsdElement {
	if g == nil {
		return nil
	}
	var els []xsdElement
	els = append(els, g.Elements...)
	if g.Sequence != nil {
		els = append(els, collectGroupElements(g.Sequence)...)
	}
	if g.Choice != nil {
		els = append(els, collectGroupElements(g.Choice)...)
	}
	return els
}

func sampleValueForSimpleType(st xsdSimpleType) string {
	if st.Restriction != nil {
		if len(st.Restriction.Enumerations) > 0 && st.Restriction.Enumerations[0].Value != "" {
			return st.Restriction.Enumerations[0].Value
		}
		if st.Restriction.Base != "" {
			return sampleValueForBuiltinXSD(stripQNamePrefix(st.Restriction.Base))
		}
	}
	return "string"
}

func sampleValueForBuiltinXSD(t string) string {
	switch strings.ToLower(t) {
	case "int", "integer", "long", "short", "byte", "nonnegativeinteger", "positiveinteger", "unsignedint", "unsignedlong":
		return "0"
	case "decimal", "float", "double":
		return "0.0"
	case "boolean":
		return "false"
	case "date":
		return "2026-01-01"
	case "datetime":
		return "2026-01-01T00:00:00Z"
	case "time":
		return "00:00:00"
	case "base64binary":
		return "QmFzZTY0"
	default:
		return "string"
	}
}

// detectBindingSOAPInfo 识别 WSDL binding 中的 SOAP 版本（1.1 / 1.2）及 style（document / rpc）
func detectBindingSOAPInfo(b wsdlBinding) (soapVer string, style string, isSOAP bool) {
	soapVer = VersionSOAP11
	style = "document"

	dec := xml.NewDecoder(bytes.NewReader(b.RawInner))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && strings.EqualFold(se.Name.Local, "binding") {
			spaceLower := strings.ToLower(se.Name.Space)
			if strings.Contains(spaceLower, "soap12") {
				soapVer = VersionSOAP12
				isSOAP = true
			} else if strings.Contains(spaceLower, "soap") {
				soapVer = VersionSOAP11
				isSOAP = true
			}
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "style") && attr.Value != "" {
					style = attr.Value
				}
				if strings.EqualFold(attr.Name.Local, "transport") && strings.Contains(strings.ToLower(attr.Value), "soap") {
					isSOAP = true
				}
			}
		}
	}
	return soapVer, style, isSOAP
}

func extractSOAPAction(rawInner []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(rawInner))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && strings.EqualFold(se.Name.Local, "operation") {
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "soapAction") {
					return strings.TrimSpace(attr.Value)
				}
			}
		}
	}
	return ""
}

func extractPortAddress(rawInner []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(rawInner))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && strings.EqualFold(se.Name.Local, "address") {
			for _, attr := range se.Attr {
				if strings.EqualFold(attr.Name.Local, "location") {
					return strings.TrimSpace(attr.Value)
				}
			}
		}
	}
	return ""
}

func extractEndpointPath(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "/"
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		withoutScheme := trimmed[strings.Index(trimmed, "://")+3:]
		slashIdx := strings.IndexByte(withoutScheme, '/')
		if slashIdx == -1 {
			return "/"
		}
		return withoutScheme[slashIdx:]
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "/" + trimmed
	}
	return trimmed
}

func detectXMLRootLocalName(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok {
			return strings.ToLower(se.Name.Local)
		}
	}
}

func stripQNamePrefix(qname string) string {
	trimmed := strings.TrimSpace(qname)
	if idx := strings.LastIndex(trimmed, ":"); idx != -1 {
		return trimmed[idx+1:]
	}
	return trimmed
}

func indentLines(s string, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		if lines[i] != "" {
			lines[i] = prefix + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// resolveZIPRelativePath 根据当前文件路径与相对引用路径计算规范化后的 ZIP 内路径
func resolveZIPRelativePath(baseFile, refLoc string) string {
	cleanRef := strings.ReplaceAll(strings.TrimSpace(refLoc), "\\", "/")
	cleanBase := strings.ReplaceAll(strings.TrimSpace(baseFile), "\\", "/")
	dir := path.Dir(cleanBase)
	if dir == "." || dir == "" {
		return path.Clean(cleanRef)
	}
	return path.Clean(path.Join(dir, cleanRef))
}
