package restful

import (
	"testing"
)

func TestParseApifoxJSON(t *testing.T) {
	apifoxData := `{
		"apiCollection": [
			{
				"name": "User Management",
				"type": "folder",
				"items": [
					{
						"name": "Get User Profile",
						"type": "api",
						"api": {
							"path": "/api/users/{id}",
							"method": "get",
							"name": "Get User Profile"
						}
					},
					{
						"name": "Create User",
						"type": "api",
						"api": {
							"path": "/api/users",
							"method": "post",
							"name": "Create User",
							"requestBody": {
								"type": "json"
							}
						}
					}
				]
			}
		]
	}`

	methods, format, err := ParseRestfulExport([]byte(apifoxData), "test.json")
	if err != nil {
		t.Fatalf("failed to parse Apifox JSON: %v", err)
	}

	if format != "apifox_json" {
		t.Errorf("expected format 'apifox_json', got %q", format)
	}

	if len(methods) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(methods))
	}

	m1 := methods[0]
	if m1.HTTPMethod != "GET" || m1.Path != "/api/users/{id}" || m1.Summary != "Get User Profile" || m1.Folder != "User Management" {
		t.Errorf("unexpected method 1: %+v", m1)
	}

	m2 := methods[1]
	if m2.HTTPMethod != "POST" || m2.Path != "/api/users" || m2.Summary != "Create User" || m2.Folder != "User Management" || m2.RequestType != "json" {
		t.Errorf("unexpected method 2: %+v", m2)
	}
}

func TestParseOpenAPIJSON(t *testing.T) {
	openapiData := `{
		"openapi": "3.0.0",
		"info": {
			"title": "Swagger Test API"
		},
		"paths": {
			"/pets": {
				"get": {
					"summary": "List all pets",
					"tags": ["pets"]
				},
				"post": {
					"summary": "Create a pet",
					"tags": ["pets"],
					"requestBody": {
						"content": {
							"multipart/form-data": {
								"schema": {}
							}
						}
					}
				}
			}
		}
	}`

	methods, format, err := ParseRestfulExport([]byte(openapiData), "openapi.json")
	if err != nil {
		t.Fatalf("failed to parse OpenAPI: %v", err)
	}

	if format != "openapi_json" {
		t.Errorf("expected format 'openapi_json', got %q", format)
	}

	if len(methods) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(methods))
	}

	var mGet, mPost ParsedMethod
	for _, m := range methods {
		if m.HTTPMethod == "GET" {
			mGet = m
		} else if m.HTTPMethod == "POST" {
			mPost = m
		}
	}

	if mGet.HTTPMethod != "GET" || mGet.Path != "/pets" || mGet.Summary != "List all pets" || mGet.Folder != "pets" {
		t.Errorf("unexpected GET method: %+v", mGet)
	}

	if mPost.HTTPMethod != "POST" || mPost.Path != "/pets" || mPost.Summary != "Create a pet" || mPost.Folder != "pets" || mPost.RequestType != "file" {
		t.Errorf("unexpected POST method: %+v", mPost)
	}
}

func TestParseSoapUIXML(t *testing.T) {
	soapuiData := `<?xml version="1.0" encoding="UTF-8"?>
<con:soapui-project name="SoapUI Rest Project" xmlns:con="http://eviware.com/soapui/config">
   <con:interface name="User REST Service" type="rest" basePath="/v1">
      <con:resource name="UserList" path="users">
         <con:method name="GetUsers" method="GET">
            <con:request name="Request 1" mediaType="application/json"/>
         </con:method>
         <con:resource name="UserDetail" path="{id}">
            <con:method name="DeleteUser" method="DELETE"/>
         </con:resource>
      </con:resource>
   </con:interface>
</con:soapui-project>`

	methods, format, err := ParseRestfulExport([]byte(soapuiData), "project.xml")
	if err != nil {
		t.Fatalf("failed to parse SoapUI XML: %v", err)
	}

	if format != "soapui_xml" {
		t.Errorf("expected format 'soapui_xml', got %q", format)
	}

	if len(methods) != 2 {
		t.Fatalf("expected 2 methods, got %d", len(methods))
	}

	var mGet, mDelete ParsedMethod
	for _, m := range methods {
		if m.HTTPMethod == "GET" {
			mGet = m
		} else if m.HTTPMethod == "DELETE" {
			mDelete = m
		}
	}

	if mGet.HTTPMethod != "GET" || mGet.Path != "/v1/users" || mGet.Summary != "GetUsers" || mGet.Folder != "User REST Service" {
		t.Errorf("unexpected GET method: %+v", mGet)
	}

	if mDelete.HTTPMethod != "DELETE" || mDelete.Path != "/v1/users/{id}" || mDelete.Summary != "DeleteUser" || mDelete.Folder != "User REST Service" {
		t.Errorf("unexpected DELETE method: %+v", mDelete)
	}
}
