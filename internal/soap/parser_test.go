package soap

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleWSDL11Dual = `<?xml version="1.0" encoding="UTF-8"?>
<wsdl:definitions xmlns:wsdl="http://schemas.xmlsoap.org/wsdl/"
                  xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/"
                  xmlns:soap12="http://schemas.xmlsoap.org/wsdl/soap12/"
                  xmlns:tns="http://example.com/orders"
                  xmlns:xsd="http://www.w3.org/2001/XMLSchema"
                  targetNamespace="http://example.com/orders"
                  name="OrderService">
  <wsdl:types>
    <xsd:schema targetNamespace="http://example.com/orders">
      <xsd:element name="GetOrderRequest">
        <xsd:complexType>
          <xsd:sequence>
            <xsd:element name="orderId" type="xsd:string"/>
            <xsd:element name="count" type="xsd:int"/>
          </xsd:sequence>
        </xsd:complexType>
      </xsd:element>
      <xsd:element name="GetOrderResponse">
        <xsd:complexType>
          <xsd:sequence>
            <xsd:element name="status" type="xsd:string"/>
          </xsd:sequence>
        </xsd:complexType>
      </xsd:element>
    </xsd:schema>
  </wsdl:types>
  <wsdl:message name="GetOrderInput">
    <wsdl:part name="parameters" element="tns:GetOrderRequest"/>
  </wsdl:message>
  <wsdl:message name="GetOrderOutput">
    <wsdl:part name="parameters" element="tns:GetOrderResponse"/>
  </wsdl:message>
  <wsdl:portType name="OrderPortType">
    <wsdl:operation name="GetOrder">
      <wsdl:input message="tns:GetOrderInput"/>
      <wsdl:output message="tns:GetOrderOutput"/>
    </wsdl:operation>
  </wsdl:portType>
  <wsdl:binding name="OrderSoap11Binding" type="tns:OrderPortType">
    <soap:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="GetOrder">
      <soap:operation soapAction="http://example.com/orders/GetOrder"/>
      <wsdl:input><soap:body use="literal"/></wsdl:input>
      <wsdl:output><soap:body use="literal"/></wsdl:output>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:binding name="OrderSoap12Binding" type="tns:OrderPortType">
    <soap12:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="GetOrder">
      <soap12:operation soapAction="http://example.com/orders/GetOrder12"/>
      <wsdl:input><soap12:body use="literal"/></wsdl:input>
      <wsdl:output><soap12:body use="literal"/></wsdl:output>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:service name="OrderService">
    <wsdl:port name="OrderSoap11Port" binding="tns:OrderSoap11Binding">
      <soap:address location="http://api.example.com:8080/ws/order11"/>
    </wsdl:port>
    <wsdl:port name="OrderSoap12Port" binding="tns:OrderSoap12Binding">
      <soap12:address location="http://api.example.com:8080/ws/order12"/>
    </wsdl:port>
  </wsdl:service>
</wsdl:definitions>`

func TestParseWSDL11DualBindings(t *testing.T) {
	ops, srcType, files, err := ParseSOAPExport([]byte(sampleWSDL11Dual), "order.wsdl")
	if err != nil {
		t.Fatalf("ParseSOAPExport failed: %v", err)
	}
	if srcType != "wsdl_xml" {
		t.Fatalf("expected sourceType wsdl_xml, got %s", srcType)
	}
	if len(files) != 0 {
		t.Fatalf("expected 0 source files for single wsdl, got %d", len(files))
	}
	if len(ops) != 2 {
		t.Fatalf("expected 2 operations (SOAP 1.1 & 1.2), got %d", len(ops))
	}

	op11 := ops[0]
	if op11.SOAPVersion != VersionSOAP11 || op11.EndpointPath != "/ws/order11" || op11.SOAPAction != "http://example.com/orders/GetOrder" {
		t.Fatalf("unexpected SOAP 1.1 operation: %+v", op11)
	}
	if !strings.Contains(op11.RequestTemplate, "<orderId>string</orderId>") || !strings.Contains(op11.RequestTemplate, "<count>0</count>") {
		t.Fatalf("expected expanded XSD elements in template, got:\n%s", op11.RequestTemplate)
	}

	op12 := ops[1]
	if op12.SOAPVersion != VersionSOAP12 || op12.EndpointPath != "/ws/order12" || op12.SOAPAction != "http://example.com/orders/GetOrder12" {
		t.Fatalf("unexpected SOAP 1.2 operation: %+v", op12)
	}
	if !strings.Contains(op12.RequestTemplate, SOAP12EnvelopeNS) {
		t.Fatalf("expected SOAP 1.2 envelope namespace in template, got:\n%s", op12.RequestTemplate)
	}
}

func TestParseWSDL20Basic(t *testing.T) {
	wsdl2 := `<?xml version="1.0" encoding="utf-8"?>
<description xmlns="http://www.w3.org/ns/wsdl"
             targetNamespace="http://example.com/v2"
             xmlns:tns="http://example.com/v2"
             xmlns:wsoap="http://www.w3.org/ns/wsdl/soap"
             xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <types>
    <xs:schema targetNamespace="http://example.com/v2">
      <xs:element name="PingReq">
        <xs:complexType>
          <xs:sequence>
            <xs:element name="message" type="xs:string"/>
          </xs:sequence>
        </xs:complexType>
      </xs:element>
    </xs:schema>
  </types>
  <interface name="PingInterface">
    <operation name="Ping" pattern="http://www.w3.org/ns/wsdl/in-out">
      <input element="tns:PingReq"/>
    </operation>
  </interface>
  <binding name="PingSoapBinding" interface="tns:PingInterface" type="http://www.w3.org/ns/wsdl/soap" wsoap:version="1.2">
    <operation ref="tns:Ping" wsoap:action="urn:Ping"/>
  </binding>
  <service name="PingService" interface="tns:PingInterface">
    <endpoint name="PingEndpoint" binding="tns:PingSoapBinding" address="http://localhost:9000/soap2/ping"/>
  </service>
</description>`

	ops, srcType, _, err := ParseSOAPExport([]byte(wsdl2), "ping_v2.wsdl")
	if err != nil {
		t.Fatalf("ParseSOAPExport wsdl2 failed: %v", err)
	}
	if srcType != "wsdl_xml" || len(ops) != 1 {
		t.Fatalf("unexpected result: srcType=%s len=%d", srcType, len(ops))
	}
	if ops[0].SOAPVersion != VersionSOAP12 || ops[0].EndpointPath != "/soap2/ping" || ops[0].SOAPAction != "urn:Ping" {
		t.Fatalf("unexpected wsdl2 op: %+v", ops[0])
	}
	if !strings.Contains(ops[0].RequestTemplate, "<message>string</message>") {
		t.Fatalf("expected <message>string</message> in template, got:\n%s", ops[0].RequestTemplate)
	}
}

func TestParseSOAPZipWithExternalXSD(t *testing.T) {
	mainWSDL := `<?xml version="1.0" encoding="UTF-8"?>
<wsdl:definitions xmlns:wsdl="http://schemas.xmlsoap.org/wsdl/"
                  xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/"
                  xmlns:tns="http://example.com/zip"
                  xmlns:xsd="http://www.w3.org/2001/XMLSchema"
                  targetNamespace="http://example.com/zip">
  <wsdl:types>
    <xsd:schema targetNamespace="http://example.com/zip">
      <xsd:include schemaLocation="schemas/types.xsd"/>
    </xsd:schema>
  </wsdl:types>
  <wsdl:message name="CreateUserInput">
    <wsdl:part name="body" element="tns:CreateUserRequest"/>
  </wsdl:message>
  <wsdl:portType name="UserPortType">
    <wsdl:operation name="CreateUser">
      <wsdl:input message="tns:CreateUserInput"/>
    </wsdl:operation>
  </wsdl:portType>
  <wsdl:binding name="UserBinding" type="tns:UserPortType">
    <soap:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="CreateUser">
      <soap:operation soapAction="urn:CreateUser"/>
      <wsdl:input><soap:body use="literal"/></wsdl:input>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:service name="UserService">
    <wsdl:port name="UserPort" binding="tns:UserBinding">
      <soap:address location="https://example.com/services/UserService"/>
    </wsdl:port>
  </wsdl:service>
</wsdl:definitions>`

	extXSD := `<?xml version="1.0" encoding="UTF-8"?>
<xsd:schema xmlns:xsd="http://www.w3.org/2001/XMLSchema"
            targetNamespace="http://example.com/zip"
            xmlns:tns="http://example.com/zip">
  <xsd:complexType name="AddressType">
    <xsd:sequence>
      <xsd:element name="city" type="xsd:string"/>
    </xsd:sequence>
  </xsd:complexType>
  <xsd:element name="CreateUserRequest">
    <xsd:complexType>
      <xsd:sequence>
        <xsd:element name="username" type="xsd:string"/>
        <xsd:element name="address" type="tns:AddressType"/>
      </xsd:sequence>
    </xsd:complexType>
  </xsd:element>
</xsd:schema>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f1, _ := zw.Create("service.wsdl")
	_, _ = f1.Write([]byte(mainWSDL))
	f2, _ := zw.Create("schemas/types.xsd")
	_, _ = f2.Write([]byte(extXSD))
	_ = zw.Close()

	ops, srcType, files, err := ParseSOAPExport(buf.Bytes(), "user-wsdl.zip")
	if err != nil {
		t.Fatalf("ParseSOAPExport zip failed: %v", err)
	}
	if srcType != "wsdl_zip" {
		t.Fatalf("expected sourceType wsdl_zip, got %s", srcType)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 source files in zip, got %d", len(files))
	}
	if len(ops) != 1 {
		t.Fatalf("expected 1 operation, got %d", len(ops))
	}
	if !strings.Contains(ops[0].RequestTemplate, "<username>string</username>") ||
		!strings.Contains(ops[0].RequestTemplate, "<city>string</city>") {
		t.Fatalf("expected external XSD nested fields in template, got:\n%s", ops[0].RequestTemplate)
	}
}

func TestParseSOAPFromURLWithExternalXSD(t *testing.T) {
	extXSD := `<?xml version="1.0" encoding="UTF-8"?>
<xsd:schema xmlns:xsd="http://www.w3.org/2001/XMLSchema"
            targetNamespace="http://example.com/remote">
  <xsd:element name="CheckHealthReq">
    <xsd:complexType>
      <xsd:sequence>
        <xsd:element name="verbose" type="xsd:boolean"/>
      </xsd:sequence>
    </xsd:complexType>
  </xsd:element>
</xsd:schema>`

	mainWSDL := `<?xml version="1.0" encoding="UTF-8"?>
<wsdl:definitions xmlns:wsdl="http://schemas.xmlsoap.org/wsdl/"
                  xmlns:soap="http://schemas.xmlsoap.org/wsdl/soap/"
                  xmlns:tns="http://example.com/remote"
                  xmlns:xsd="http://www.w3.org/2001/XMLSchema"
                  targetNamespace="http://example.com/remote">
  <wsdl:types>
    <xsd:schema targetNamespace="http://example.com/remote">
      <xsd:import namespace="http://example.com/remote" schemaLocation="/ws/health?xsd=1"/>
    </xsd:schema>
  </wsdl:types>
  <wsdl:message name="CheckHealthInput">
    <wsdl:part name="parameters" element="tns:CheckHealthReq"/>
  </wsdl:message>
  <wsdl:portType name="HealthPort">
    <wsdl:operation name="CheckHealth">
      <wsdl:input message="tns:CheckHealthInput"/>
    </wsdl:operation>
  </wsdl:portType>
  <wsdl:binding name="HealthBinding" type="tns:HealthPort">
    <soap:binding style="document" transport="http://schemas.xmlsoap.org/soap/http"/>
    <wsdl:operation name="CheckHealth">
      <soap:operation soapAction="urn:CheckHealth"/>
      <wsdl:input><soap:body use="literal"/></wsdl:input>
    </wsdl:operation>
  </wsdl:binding>
  <wsdl:service name="HealthService">
    <wsdl:port name="HealthPort" binding="tns:HealthBinding">
      <soap:address location="http://127.0.0.1/ws/health"/>
    </wsdl:port>
  </wsdl:service>
</wsdl:definitions>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		if r.URL.Query().Get("xsd") == "1" {
			_, _ = w.Write([]byte(extXSD))
			return
		}
		_, _ = w.Write([]byte(mainWSDL))
	}))
	defer srv.Close()

	ops, srcType, files, raw, fileName, err := ParseSOAPFromURL(srv.URL + "/ws/health?wsdl")
	if err != nil {
		t.Fatalf("ParseSOAPFromURL failed: %v", err)
	}
	if srcType != "wsdl_url" {
		t.Fatalf("expected sourceType wsdl_url, got %s", srcType)
	}
	if len(raw) == 0 || fileName == "" {
		t.Fatalf("expected raw bytes and inferred filename")
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 collected files (wsdl + xsd), got %d", len(files))
	}
	if len(ops) != 1 || !strings.Contains(ops[0].RequestTemplate, "<verbose>false</verbose>") {
		t.Fatalf("expected expanded remote XSD field, got ops=%+v", ops)
	}
}

func TestParseSoapUISOAPXML(t *testing.T) {
	soapUIXML := `<?xml version="1.0" encoding="UTF-8"?>
<con:soapui-project name="DemoSOAPProject" xmlns:con="http://eviware.com/soapui/config" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <con:interface xsi:type="con:WsdlInterface" name="UserSoap11" type="wsdl" soapVersion="1_1">
    <con:endpoints>
      <con:endpoint>http://localhost:8080/soap/user</con:endpoint>
    </con:endpoints>
    <con:operation name="GetUser" action="urn:GetUser">
      <con:call name="Request 1">
        <con:request><![CDATA[<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body><GetUser><id>1001</id></GetUser></soapenv:Body></soapenv:Envelope>]]></con:request>
      </con:call>
    </con:operation>
  </con:interface>
  <con:interface xsi:type="con:WsdlInterface" name="OrderSoap12" type="wsdl" soapVersion="1_2">
    <con:endpoints>
      <con:endpoint>http://localhost:8080/soap12/order</con:endpoint>
    </con:endpoints>
    <con:operation name="SubmitOrder" action="urn:SubmitOrder">
      <con:call name="Request 1">
        <con:request><![CDATA[<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body><SubmitOrder/></soap:Body></soap:Envelope>]]></con:request>
      </con:call>
    </con:operation>
  </con:interface>
</con:soapui-project>`

	ops, srcType, _, err := ParseSOAPExport([]byte(soapUIXML), "soapui.xml")
	if err != nil {
		t.Fatalf("ParseSOAPExport soapui failed: %v", err)
	}
	if srcType != "soapui_soap_xml" || len(ops) != 2 {
		t.Fatalf("unexpected result: srcType=%s len=%d", srcType, len(ops))
	}
	if ops[0].SOAPVersion != VersionSOAP11 || ops[0].EndpointPath != "/soap/user" || ops[0].SOAPAction != "urn:GetUser" {
		t.Fatalf("unexpected soapui op0: %+v", ops[0])
	}
	if len(ops[0].Examples) != 1 || ops[0].Examples[0].Name != "Request 1" || !strings.Contains(ops[0].Examples[0].RequestBody, "<id>1001</id>") {
		t.Fatalf("expected soapui call extracted as example, got: %+v", ops[0].Examples)
	}
	if ops[1].SOAPVersion != VersionSOAP12 || ops[1].EndpointPath != "/soap12/order" || ops[1].SOAPAction != "urn:SubmitOrder" {
		t.Fatalf("unexpected soapui op1: %+v", ops[1])
	}
}

func TestParseApifoxSOAPJSON(t *testing.T) {
	apifoxJSON := `{
  "apifoxProject": "1.0.0",
  "info": { "name": "soap-demo" },
  "apiCollection": [
    {
      "name": "根目录",
      "items": [
        {
          "name": "billing",
          "items": [
            {
              "name": "do_query",
              "api": {
                "method": "post",
                "path": "/infosystem/ws/query",
                "parameters": {
                  "header": [
                    { "name": "Content-Type", "example": "text/xml; charset=utf-8" },
                    { "name": "SOAPAction", "example": "urn:do_query" }
                  ]
                },
                "requestBody": {
                  "type": "application/xml",
                  "examples": [
                    { "value": "<soap:Envelope xmlns:soap=\"http://schemas.xmlsoap.org/soap/envelope/\"><soap:Body><do_query/></soap:Body></soap:Envelope>" }
                  ]
                },
                "cases": [
                  {
                    "name": "查询余额用例",
                    "parameters": {
                      "header": [
                        { "relatedName": "Content-Type", "value": "text/xml; charset=utf-8", "enable": true, "isDelete": false },
                        { "name": "X-Custom", "value": "abc", "enable": true, "isDelete": false },
                        { "name": "X-Disabled", "value": "no", "enable": false, "isDelete": false }
                      ]
                    },
                    "requestBody": {
                      "data": "<soapenv:Envelope xmlns:soapenv=\"http://schemas.xmlsoap.org/soap/envelope/\"><soapenv:Body><do_query><acct>1001</acct></do_query></soapenv:Body></soapenv:Envelope>"
                    }
                  }
                ]
              }
            }
          ]
        }
      ]
    }
  ]
}`

	ops, srcType, _, err := ParseSOAPExport([]byte(apifoxJSON), "soap.apifox.json")
	if err != nil {
		t.Fatalf("ParseSOAPExport apifox failed: %v", err)
	}
	if srcType != "apifox_soap_json" || len(ops) != 1 {
		t.Fatalf("unexpected result: srcType=%s len=%d", srcType, len(ops))
	}
	if ops[0].ServiceName != "billing" || ops[0].EndpointPath != "/infosystem/ws/query" || ops[0].OperationName != "do_query" || ops[0].SOAPAction != "urn:do_query" {
		t.Fatalf("unexpected apifox op: %+v", ops[0])
	}
	if len(ops[0].Examples) != 1 || ops[0].Examples[0].Name != "查询余额用例" {
		t.Fatalf("expected 1 apifox case example, got: %+v", ops[0].Examples)
	}
	if !strings.Contains(ops[0].Examples[0].MetadataJSON, `"X-Custom":"abc"`) || strings.Contains(ops[0].Examples[0].MetadataJSON, "X-Disabled") {
		t.Fatalf("unexpected example metadata: %s", ops[0].Examples[0].MetadataJSON)
	}
}

func TestParseRepoApifoxSOAPSampleIfPresent(t *testing.T) {
	samplePath := filepath.Join("..", "..", "soap.apifox.json")
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Skip("soap.apifox.json not present in workspace root")
	}
	ops, srcType, _, err := ParseSOAPExport(data, "soap.apifox.json")
	if err != nil {
		t.Fatalf("failed to parse repo soap.apifox.json: %v", err)
	}
	if srcType != "apifox_soap_json" {
		t.Fatalf("expected apifox_soap_json, got %s", srcType)
	}
	if len(ops) < 900 {
		t.Fatalf("expected >= 900 operations from soap.apifox.json, got %d", len(ops))
	}
	totalExamples := 0
	foundTargetExample := false
	for _, op := range ops {
		totalExamples += len(op.Examples)
		if op.ServiceName == "云化" && op.OperationName == "do_adjustBalance" {
			for _, ex := range op.Examples {
				if ex.Name == "调整免费资源" && strings.Contains(ex.RequestBody, "do_adjustBalance") {
					foundTargetExample = true
				}
			}
		}
	}
	if totalExamples < 1000 {
		t.Fatalf("expected >= 1000 examples from soap.apifox.json, got %d", totalExamples)
	}
	if !foundTargetExample {
		t.Fatalf("expected to find case '调整免费资源' under 云化/do_adjustBalance")
	}
}
