package soap

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	subNotAuthorized = "ter:NotAuthorized"
	subInvalidArgVal = "ter:InvalidArgVal"
	subNoProfile     = "ter:NoProfile"
	codeSender       = "Sender"
)

// issue154FaultXML is the fault a TP-Link TL-IPC689-A4 and a Hikvision
// DS-IPC-K34HV2-LT return for a wrong password (issue #154).
const issue154FaultXML = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope" xmlns:ter="http://www.onvif.org/ver10/error">
  <SOAP-ENV:Body>
    <SOAP-ENV:Fault>
      <SOAP-ENV:Code>
        <SOAP-ENV:Value>SOAP-ENV:Sender</SOAP-ENV:Value>
        <SOAP-ENV:Subcode>
          <SOAP-ENV:Value>ter:NotAuthorized</SOAP-ENV:Value>
        </SOAP-ENV:Subcode>
      </SOAP-ENV:Code>
      <SOAP-ENV:Reason>
        <SOAP-ENV:Text xml:lang="en">Authority failure</SOAP-ENV:Text>
      </SOAP-ENV:Reason>
    </SOAP-ENV:Fault>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

// faultEnvelope wraps a Code element in a minimal SOAP 1.2 fault envelope.
func faultEnvelope(code, reason string) string {
	return `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
    xmlns:ter="http://www.onvif.org/ver10/error"
    xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd">
  <s:Body><s:Fault>` + code + `<s:Reason><s:Text>` + reason + `</s:Text></s:Reason></s:Fault></s:Body>
</s:Envelope>`
}

// callAgainst serves body with status and returns the error Call reports.
func callAgainst(t *testing.T, status int, body string) error {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/soap+xml")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	client := NewClient(&http.Client{Timeout: 5 * time.Second}, "", "")

	var resp struct{}

	return client.Call(context.Background(), server.URL, "", struct{}{}, &resp)
}

func TestCallFaultKeepsSubcode(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			err := callAgainst(t, status, issue154FaultXML)

			var fault *FaultError
			if !errors.As(err, &fault) {
				t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
			}

			want := &FaultError{
				Code:     "SOAP-ENV:Sender",
				Subcodes: []string{subNotAuthorized},
				Reason:   "Authority failure",
			}
			if !reflect.DeepEqual(fault, want) {
				t.Errorf("fault = %+v, want %+v", fault, want)
			}

			if !strings.Contains(err.Error(), "SOAP fault: [SOAP-ENV:Sender/ter:NotAuthorized] Authority failure") {
				t.Errorf("err = %q, want it to name the code, subcode and reason", err)
			}

			if !errors.Is(err, ErrSOAPFault) {
				t.Errorf("errors.Is(err, ErrSOAPFault) = false, err = %v", err)
			}

			if !errors.Is(err, ErrAuthenticationFailed) {
				t.Errorf("errors.Is(err, ErrAuthenticationFailed) = false, err = %v", err)
			}
		})
	}
}

func TestCallFaultNestedSubcodes(t *testing.T) {
	err := callAgainst(t, http.StatusBadRequest, faultEnvelope(`<s:Code>
    <s:Value>s:Sender</s:Value>
    <s:Subcode><s:Value>ter:InvalidArgVal</s:Value>
      <s:Subcode><s:Value>ter:NoProfile</s:Value></s:Subcode>
    </s:Subcode>
  </s:Code>`, "No such profile"))

	var fault *FaultError
	if !errors.As(err, &fault) {
		t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
	}

	if want := []string{subInvalidArgVal, subNoProfile}; !reflect.DeepEqual(fault.Subcodes, want) {
		t.Errorf("Subcodes = %q, want %q (outermost first)", fault.Subcodes, want)
	}

	if !strings.Contains(err.Error(), "[s:Sender/ter:InvalidArgVal/ter:NoProfile] No such profile") {
		t.Errorf("err = %q, want the full subcode chain", err)
	}

	if errors.Is(err, ErrAuthenticationFailed) {
		t.Errorf("errors.Is(err, ErrAuthenticationFailed) = true for an argument fault, err = %v", err)
	}
}

func TestCallFaultAuthenticationSubcodes(t *testing.T) {
	tests := []struct {
		name     string
		subcode  string
		wantAuth bool
	}{
		{name: "ONVIF NotAuthorized", subcode: subNotAuthorized, wantAuth: true},
		{name: "WS-Security FailedAuthentication", subcode: "wsse:FailedAuthentication", wantAuth: true},
		{name: "unprefixed NotAuthorized", subcode: "NotAuthorized", wantAuth: true},
		{name: "surrounding whitespace", subcode: "\n  ter:NotAuthorized\n", wantAuth: true},
		{name: "ActionNotSupported", subcode: "ter:ActionNotSupported", wantAuth: false},
		{name: "lookalike local name", subcode: "ter:NotAuthorizedYet", wantAuth: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := callAgainst(t, http.StatusBadRequest, faultEnvelope(
				`<s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>`+tt.subcode+`</s:Value></s:Subcode></s:Code>`,
				"refused"))

			if got := errors.Is(err, ErrAuthenticationFailed); got != tt.wantAuth {
				t.Errorf("errors.Is(err, ErrAuthenticationFailed) = %v, want %v (err = %v)", got, tt.wantAuth, err)
			}

			if !errors.Is(err, ErrSOAPFault) {
				t.Errorf("errors.Is(err, ErrSOAPFault) = false, err = %v", err)
			}
		})
	}
}

func TestCallFaultWithoutSubcode(t *testing.T) {
	err := callAgainst(t, http.StatusInternalServerError, faultEnvelope(
		`<s:Code><s:Value>s:Receiver</s:Value></s:Code>`, "Internal error"))

	var fault *FaultError
	if !errors.As(err, &fault) {
		t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
	}

	if fault.Subcodes != nil {
		t.Errorf("Subcodes = %q, want nil", fault.Subcodes)
	}

	if !strings.Contains(err.Error(), "SOAP fault: [s:Receiver] Internal error") {
		t.Errorf("err = %q, want the code without a trailing slash", err)
	}
}

func TestCallUnauthorizedStatus(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantFault bool
	}{
		{name: "HTML body", body: "<html>401 Unauthorized</html>", wantFault: false},
		{name: "empty body", body: "", wantFault: false},
		{
			name:      "fault without an auth subcode",
			body:      faultEnvelope(`<s:Code><s:Value>s:Sender</s:Value></s:Code>`, "Sender not authorized"),
			wantFault: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := callAgainst(t, http.StatusUnauthorized, tt.body)

			if !errors.Is(err, ErrAuthenticationFailed) {
				t.Errorf("errors.Is(err, ErrAuthenticationFailed) = false for HTTP 401, err = %v", err)
			}

			if !errors.Is(err, ErrHTTPRequestFailed) {
				t.Errorf("errors.Is(err, ErrHTTPRequestFailed) = false, err = %v", err)
			}

			if got := errors.Is(err, ErrSOAPFault); got != tt.wantFault {
				t.Errorf("errors.Is(err, ErrSOAPFault) = %v, want %v (err = %v)", got, tt.wantFault, err)
			}

			if !strings.Contains(err.Error(), "status 401") {
				t.Errorf("err = %q, want it to name the status", err)
			}
		})
	}
}

func TestCallOtherErrorStatusIsNotAuthentication(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		err := callAgainst(t, status, "<html>nope</html>")
		if errors.Is(err, ErrAuthenticationFailed) {
			t.Errorf("status %d: errors.Is(err, ErrAuthenticationFailed) = true, err = %v", status, err)
		}
	}
}

func TestFaultErrorHasSubcode(t *testing.T) {
	fault := &FaultError{Code: "env:Sender", Subcodes: []string{subInvalidArgVal, subNoProfile}}

	tests := []struct {
		name string
		want bool
	}{
		{name: subNoProfile, want: true},
		{name: "NoProfile", want: true},
		{name: "onvif:InvalidArgVal", want: true}, // prefixes are document-local
		{name: subNotAuthorized, want: false},
		{name: codeSender, want: false}, // the Code is not a subcode
		{name: "", want: false},
	}

	for _, tt := range tests {
		if got := fault.HasSubcode(tt.name); got != tt.want {
			t.Errorf("HasSubcode(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestFaultMarshalsSubcodeChain(t *testing.T) {
	envelope := Envelope{Body: Body{Fault: &Fault{
		Code:    "env:Sender",
		Subcode: &Subcode{Value: subInvalidArgVal, Subcode: &Subcode{Value: subNoProfile}},
		Reason:  "No such profile",
	}}}

	out, err := xml.Marshal(envelope)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	err = unmarshalResponse(out, &struct{}{})

	var fault *FaultError
	if !errors.As(err, &fault) {
		t.Fatalf("round trip: errors.As(err, *FaultError) = false, err = %v\n%s", err, out)
	}

	if want := []string{subInvalidArgVal, subNoProfile}; !reflect.DeepEqual(fault.Subcodes, want) {
		t.Errorf("round trip Subcodes = %q, want %q\n%s", fault.Subcodes, want, out)
	}
}

func TestFaultMarshalsWithoutSubcode(t *testing.T) {
	out, err := xml.Marshal(Envelope{Body: Body{Fault: &Fault{Code: "Receiver", Reason: "boom"}}})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	if strings.Contains(string(out), "Subcode") {
		t.Errorf("Marshal() = %s, want no Subcode element", out)
	}
}
