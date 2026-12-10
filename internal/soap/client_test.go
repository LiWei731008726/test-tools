package soap

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvokeSOAP11And12HeadersAndResponse(t *testing.T) {
	var capturedCT string
	var capturedAction string
	var capturedCustom string
	var capturedBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedCT = r.Header.Get("Content-Type")
		capturedAction = r.Header.Get("SOAPAction")
		capturedCustom = r.Header.Get("X-Trace-Id")
		b, _ := io.ReadAll(r.Body)
		capturedBody = string(b)

		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		_, _ = w.Write([]byte(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><GetOrderResponse><status>OK</status></GetOrderResponse></soap:Body></soap:Envelope>`))
	}))
	defer srv.Close()

	// 1. 验证 SOAP 1.1
	res11, err := InvokeSOAP(
		"/ws/order",
		srv.URL,
		0,
		false,
		VersionSOAP11,
		"http://example.com/GetOrder",
		`{"X-Trace-Id":"trace-123"}`,
		`<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body><GetOrder/></soapenv:Body></soapenv:Envelope>`,
		10,
	)
	if err != nil {
		t.Fatalf("InvokeSOAP 1.1 failed: %v", err)
	}
	if res11.IsFault || !strings.HasPrefix(res11.Status, "200") {
		t.Fatalf("unexpected 1.1 result: %+v", res11)
	}
	if !strings.Contains(capturedCT, "text/xml") {
		t.Fatalf("expected text/xml Content-Type for SOAP 1.1, got %q", capturedCT)
	}
	if capturedAction != `"http://example.com/GetOrder"` {
		t.Fatalf("expected quoted SOAPAction header, got %q", capturedAction)
	}
	if capturedCustom != "trace-123" || !strings.Contains(capturedBody, "<GetOrder/>") {
		t.Fatalf("unexpected custom header or body: %q / %q", capturedCustom, capturedBody)
	}
	if !strings.Contains(res11.ResponseXML, "\n") {
		t.Fatalf("expected formatted multi-line XML response, got: %s", res11.ResponseXML)
	}

	// 2. 验证 SOAP 1.2
	res12, err := InvokeSOAP(
		"/ws/order12",
		srv.URL,
		0,
		false,
		VersionSOAP12,
		"urn:GetOrder12",
		`{}`,
		`<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body><GetOrder/></soap:Body></soap:Envelope>`,
		10,
	)
	if err != nil {
		t.Fatalf("InvokeSOAP 1.2 failed: %v", err)
	}
	if res12.IsFault {
		t.Fatalf("expected no fault for SOAP 1.2, got %+v", res12)
	}
	if !strings.Contains(capturedCT, "application/soap+xml") || !strings.Contains(capturedCT, `action="urn:GetOrder12"`) {
		t.Fatalf("expected application/soap+xml with action for SOAP 1.2, got %q", capturedCT)
	}
}

func TestInvokeSOAPFaultDetection(t *testing.T) {
	t.Run("SOAP 1.1 Fault", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><soap:Fault><faultcode>soap:Client</faultcode><faultstring>Invalid order id</faultstring></soap:Fault></soap:Body></soap:Envelope>`))
		}))
		defer srv.Close()

		res, err := InvokeSOAP("/ws", srv.URL, 0, false, VersionSOAP11, "", "{}", "<xml/>", 5)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsFault || !strings.Contains(res.Status, "SOAP_FAULT") || !strings.Contains(res.ErrorMessage, "Invalid order id") {
			t.Fatalf("expected SOAP 1.1 Fault detection, got %+v", res)
		}
	})

	t.Run("SOAP 1.2 Fault", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope"><env:Body><env:Fault><env:Code><env:Value>env:Sender</env:Value></env:Code><env:Reason><env:Text xml:lang="en">Missing header</env:Text></env:Reason></env:Fault></env:Body></env:Envelope>`))
		}))
		defer srv.Close()

		res, err := InvokeSOAP("/ws", srv.URL, 0, false, VersionSOAP12, "", "{}", "<xml/>", 5)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsFault || !strings.Contains(res.Status, "SOAP_FAULT") || !strings.Contains(res.ErrorMessage, "Missing header") {
			t.Fatalf("expected SOAP 1.2 Fault detection, got %+v", res)
		}
	})
}

func TestFormatXMLPreservesPrefixes(t *testing.T) {
	raw := `<?xml version="1.0" encoding="utf-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Header/><soapenv:Body><tns:Echo><tns:msg>hello</tns:msg></tns:Echo></soapenv:Body></soapenv:Envelope>`
	formatted, err := FormatXML(raw)
	if err != nil {
		t.Fatalf("FormatXML failed: %v", err)
	}
	if !strings.Contains(formatted, "<soapenv:Envelope") || !strings.Contains(formatted, "  <soapenv:Header/>") || !strings.Contains(formatted, "<tns:msg>hello</tns:msg>") {
		t.Fatalf("unexpected formatted xml:\n%s", formatted)
	}
}
