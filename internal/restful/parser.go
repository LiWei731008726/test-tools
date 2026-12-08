package restful

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strings"
)

type ParsedMethod struct {
	HTTPMethod  string
	Path        string
	Summary     string
	RequestType string // "json", "form-data", "file"
	Folder      string
}

// ParseRestfulExport auto-detects the format and parses it into ParsedMethods.
// It returns the methods list, the detected format name, and any error.
func ParseRestfulExport(data []byte, filename string) ([]ParsedMethod, string, error) {
	lowerFilename := strings.ToLower(filename)
	contentStr := string(data)

	// 1. Check if it's SoapUI XML
	if strings.HasSuffix(lowerFilename, ".xml") || strings.Contains(contentStr, "<con:soapui-project") || strings.Contains(contentStr, "<soapui-project") {
		methods, err := ParseSoapUIXML(data)
		if err != nil {
			return nil, "", fmt.Errorf("failed to parse SoapUI XML: %w", err)
		}
		return methods, "soapui_xml", nil
	}

	// 2. Check if it's JSON (Apifox or OpenAPI)
	if strings.HasSuffix(lowerFilename, ".json") || (strings.HasPrefix(strings.TrimSpace(contentStr), "{") || strings.HasPrefix(strings.TrimSpace(contentStr), "[")) {
		// Try to detect Apifox native JSON
		if strings.Contains(contentStr, "\"apiCollection\"") {
			methods, err := ParseApifoxJSON(data)
			if err != nil {
				return nil, "", fmt.Errorf("failed to parse Apifox JSON: %w", err)
			}
			return methods, "apifox_json", nil
		}

		// Try to detect OpenAPI
		if strings.Contains(contentStr, "\"openapi\"") || strings.Contains(contentStr, "\"swagger\"") || strings.Contains(contentStr, "\"paths\"") {
			methods, err := ParseOpenAPIJSON(data)
			if err != nil {
				return nil, "", fmt.Errorf("failed to parse OpenAPI JSON: %w", err)
			}
			return methods, "openapi_json", nil
		}
	}

	return nil, "", fmt.Errorf("unsupported RESTful configuration format. Please import Apifox JSON, OpenAPI JSON, or SoapUI XML")
}

// --- SoapUI XML Parser ---

type SoapUIProject struct {
	XMLName    xml.Name          `xml:"soapui-project"`
	Name       string            `xml:"name,attr"`
	Interfaces []SoapUIInterface `xml:"interface"`
}

type SoapUIInterface struct {
	Name      string           `xml:"name,attr"`
	Type      string           `xml:"type,attr"` // "rest" or "soap"
	BasePath  string           `xml:"basePath,attr"`
	Resources []SoapUIResource `xml:"resource"`
}

type SoapUIResource struct {
	Name      string           `xml:"name,attr"`
	Path      string           `xml:"path,attr"`
	Methods   []SoapUIMethod   `xml:"method"`
	Resources []SoapUIResource `xml:"resource"`
}

type SoapUIMethod struct {
	Name     string          `xml:"name,attr"`
	Method   string          `xml:"method,attr"` // GET, POST, etc.
	Requests []SoapUIRequest `xml:"request"`
}

type SoapUIRequest struct {
	Name      string `xml:"name,attr"`
	MediaType string `xml:"mediaType,attr"`
}

func ParseSoapUIXML(data []byte) ([]ParsedMethod, error) {
	var proj SoapUIProject
	if err := xml.Unmarshal(data, &proj); err != nil {
		return nil, err
	}

	var methods []ParsedMethod
	for _, inf := range proj.Interfaces {
		// SoapUI REST projects will have type="rest"
		if inf.Type != "rest" && inf.Name == "" {
			continue
		}

		// Traverse resource tree recursively
		basePath := inf.BasePath
		if basePath == "" || basePath == "/" {
			basePath = ""
		}
		traverseSoapUIResources(inf.Resources, basePath, inf.Name, &methods)
	}

	return methods, nil
}

func traverseSoapUIResources(resources []SoapUIResource, parentPath string, folder string, methodsList *[]ParsedMethod) {
	for _, res := range resources {
		// Clean and join paths
		cleanResPath := strings.TrimPrefix(res.Path, "/")
		var currentPath string
		if parentPath == "" || parentPath == "/" {
			currentPath = "/" + cleanResPath
		} else {
			currentPath = parentPath + "/" + cleanResPath
		}
		
		currentPath = strings.ReplaceAll(currentPath, "//", "/")
		if !strings.HasPrefix(currentPath, "/") {
			currentPath = "/" + currentPath
		}

		for _, m := range res.Methods {
			reqType := "json" // default
			if len(m.Requests) > 0 {
				media := strings.ToLower(m.Requests[0].MediaType)
				if strings.Contains(media, "form-urlencoded") {
					reqType = "form-data"
				} else if strings.Contains(media, "multipart") || strings.Contains(media, "octet-stream") {
					reqType = "file"
				}
			}

			summary := m.Name
			if summary == "" {
				summary = res.Name
			}

			*methodsList = append(*methodsList, ParsedMethod{
				HTTPMethod:  strings.ToUpper(m.Method),
				Path:        currentPath,
				Summary:     summary,
				RequestType: reqType,
				Folder:      folder,
			})
		}

		if len(res.Resources) > 0 {
			traverseSoapUIResources(res.Resources, currentPath, folder, methodsList)
		}
	}
}

// --- Apifox Native JSON Parser ---

type ApifoxExport struct {
	ApiCollection []ApifoxNode `json:"apiCollection"`
}

type ApifoxNode struct {
	Name  string       `json:"name"`
	Type  string       `json:"type"` // "api" or "folder"
	Items []ApifoxNode `json:"items"`
	API   *ApifoxAPI   `json:"api"`
}

type ApifoxAPI struct {
	Path        string         `json:"path"`
	Method      string         `json:"method"`
	Name        string         `json:"name"`
	RequestBody *ApifoxReqBody `json:"requestBody"`
	Parameters  interface{}    `json:"parameters"`
}

type ApifoxReqBody struct {
	Type       string            `json:"type"` // "json", "form-data", "binary", etc.
	Parameters []ApifoxParameter `json:"parameters"`
}

type ApifoxParameter struct {
	Name string `json:"name"`
	Type string `json:"type"` // "string", "file", etc.
}

func ParseApifoxJSON(data []byte) ([]ParsedMethod, error) {
	var export ApifoxExport
	if err := json.Unmarshal(data, &export); err != nil {
		return nil, err
	}

	var methods []ParsedMethod
	traverseApifoxNodes(export.ApiCollection, "Apifox APIs", &methods)
	return methods, nil
}

func traverseApifoxNodes(nodes []ApifoxNode, folderName string, methodsList *[]ParsedMethod) {
	for _, node := range nodes {
		if node.Type == "folder" || (node.Items != nil && len(node.Items) > 0) {
			currentFolder := folderName
			if currentFolder == "Apifox APIs" {
				currentFolder = node.Name
			} else {
				currentFolder = currentFolder + "/" + node.Name
			}
			traverseApifoxNodes(node.Items, currentFolder, methodsList)
		} else if node.API != nil || node.Type == "api" {
			api := node.API
			if api == nil {
				continue
			}

			reqType := "json" // default
			if api.RequestBody != nil {
				t := strings.ToLower(api.RequestBody.Type)
				if strings.Contains(t, "form") {
					reqType = "form-data"
				} else if strings.Contains(t, "binary") || strings.Contains(t, "file") {
					reqType = "file"
				}
				// Also check parameters inside requestBody
				for _, param := range api.RequestBody.Parameters {
					if param.Type == "file" {
						reqType = "file"
						break
					}
				}
			}

			summary := node.Name
			if summary == "" {
				summary = api.Name
			}
			if summary == "" {
				summary = api.Path
			}

			*methodsList = append(*methodsList, ParsedMethod{
				HTTPMethod:  strings.ToUpper(api.Method),
				Path:        api.Path,
				Summary:     summary,
				RequestType: reqType,
				Folder:      folderName,
			})
		}
	}
}

// --- OpenAPI / Swagger JSON Parser ---

type OpenAPIExport struct {
	OpenAPI string                            `json:"openapi"`
	Swagger string                            `json:"swagger"`
	Paths   map[string]map[string]OpenAPIOper `json:"paths"`
}

type OpenAPIOper struct {
	Summary     string          `json:"summary"`
	Description string          `json:"description"`
	Tags        []string        `json:"tags"`
	RequestBody *OpenAPIReqBody `json:"requestBody"`
}

type OpenAPIReqBody struct {
	Content map[string]interface{} `json:"content"`
}

func ParseOpenAPIJSON(data []byte) ([]ParsedMethod, error) {
	var openapi OpenAPIExport
	if err := json.Unmarshal(data, &openapi); err != nil {
		return nil, err
	}

	var methods []ParsedMethod
	for path, methodsMap := range openapi.Paths {
		for method, oper := range methodsMap {
			// Skip path level configs like parameters
			if method == "parameters" {
				continue
			}

			reqType := "json" // default
			if oper.RequestBody != nil && oper.RequestBody.Content != nil {
				for contentType := range oper.RequestBody.Content {
					ct := strings.ToLower(contentType)
					if strings.Contains(ct, "form-urlencoded") {
						reqType = "form-data"
					} else if strings.Contains(ct, "multipart") || strings.Contains(ct, "octet-stream") {
						reqType = "file"
					}
				}
			}

			folder := "OpenAPI APIs"
			if len(oper.Tags) > 0 {
				folder = oper.Tags[0]
			}

			summary := oper.Summary
			if summary == "" {
				summary = oper.Description
			}
			if summary == "" {
				summary = path
			}

			methods = append(methods, ParsedMethod{
				HTTPMethod:  strings.ToUpper(method),
				Path:        path,
				Summary:     summary,
				RequestType: reqType,
				Folder:      folder,
			})
		}
	}

	return methods, nil
}
