package onvif

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// newStatusTestServer answers every request with status and body.
func newStatusTestServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/soap+xml")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return server
}

// TestFaultSubcodeReachesCaller pins issue #154: a camera that rejects the
// credentials with ter:NotAuthorized must be told apart from any other fault
// without matching the vendor's Reason text.
func TestFaultSubcodeReachesCaller(t *testing.T) {
	const notAuthorized = `<?xml version="1.0" encoding="UTF-8"?>
<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope" xmlns:ter="http://www.onvif.org/ver10/error">
  <SOAP-ENV:Body>
    <SOAP-ENV:Fault>
      <SOAP-ENV:Code>
        <SOAP-ENV:Value>SOAP-ENV:Sender</SOAP-ENV:Value>
        <SOAP-ENV:Subcode><SOAP-ENV:Value>ter:NotAuthorized</SOAP-ENV:Value></SOAP-ENV:Subcode>
      </SOAP-ENV:Code>
      <SOAP-ENV:Reason><SOAP-ENV:Text xml:lang="en">Authority failure</SOAP-ENV:Text></SOAP-ENV:Reason>
    </SOAP-ENV:Fault>
  </SOAP-ENV:Body>
</SOAP-ENV:Envelope>`

	server := newStatusTestServer(t, http.StatusBadRequest, notAuthorized)

	client, err := NewClient(server.URL, WithCredentials("admin", "wrong-password"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, err = client.GetDeviceInformation(context.Background())

	var fault *SOAPFaultError
	if !errors.As(err, &fault) {
		t.Fatalf("errors.As(err, *SOAPFaultError) = false, err = %v", err)
	}

	if want := []string{"ter:NotAuthorized"}; !reflect.DeepEqual(fault.Subcodes, want) {
		t.Errorf("Subcodes = %q, want %q", fault.Subcodes, want)
	}

	if !fault.HasSubcode("ter:NotAuthorized") {
		t.Error(`HasSubcode("ter:NotAuthorized") = false, want true`)
	}

	for _, target := range []error{ErrAuthenticationFailed, ErrSOAPFault, ErrHTTPRequestFailed} {
		if !errors.Is(err, target) {
			t.Errorf("errors.Is(err, %q) = false, err = %v", target, err)
		}
	}

	if !IsONVIFError(err) {
		t.Errorf("IsONVIFError(err) = false for a SOAP fault, err = %v", err)
	}
}

func TestOtherFaultIsNotAuthentication(t *testing.T) {
	server := newSOAPFaultTestServer(t)

	client, err := NewClient(server.URL)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, err = client.GetDeviceInformation(context.Background())

	if !errors.Is(err, ErrSOAPFault) {
		t.Errorf("errors.Is(err, ErrSOAPFault) = false, err = %v", err)
	}

	if errors.Is(err, ErrAuthenticationFailed) {
		t.Errorf("errors.Is(err, ErrAuthenticationFailed) = true for a Receiver fault, err = %v", err)
	}
}

func TestHTTPUnauthorizedIsAuthentication(t *testing.T) {
	server := newStatusTestServer(t, http.StatusUnauthorized, "<html>401 Unauthorized</html>")

	client, err := NewClient(server.URL, WithCredentials("admin", "wrong-password"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, err = client.GetDeviceInformation(context.Background())

	if !errors.Is(err, ErrAuthenticationFailed) {
		t.Errorf("errors.Is(err, ErrAuthenticationFailed) = false for HTTP 401, err = %v", err)
	}

	if IsONVIFError(err) {
		t.Errorf("IsONVIFError(err) = true for a 401 without a SOAP fault, err = %v", err)
	}
}
