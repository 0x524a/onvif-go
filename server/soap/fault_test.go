package soap

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	originsoap "github.com/0x524a/onvif-go/internal/soap"
)

type testActionRequest struct {
	XMLName xml.Name `xml:"TestAction"`
}

// callHandler sends a TestAction request to handler through the library's own
// SOAP client, so the test sees the fault exactly as a library user would.
func callHandler(t *testing.T, handler *Handler, username, password string) error {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client := originsoap.NewClient(&http.Client{Timeout: 5 * time.Second}, username, password)

	var resp testActionResponse

	//nolint:wrapcheck // returned untouched so the test can inspect it with errors.As
	return client.Call(context.Background(), server.URL, "", &testActionRequest{}, &resp)
}

func TestWrongPasswordFaultIsNotAuthorized(t *testing.T) {
	handler := NewHandler("admin", "correct_password")
	handler.RegisterHandler("TestAction", func(body interface{}) (interface{}, error) {
		return &testActionResponse{Result: testResultSuccess}, nil
	})

	err := callHandler(t, handler, "admin", "wrong_password")

	var fault *originsoap.FaultError
	if !errors.As(err, &fault) {
		t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
	}

	if !fault.HasSubcode("ter:NotAuthorized") {
		t.Errorf("Subcodes = %q, want ter:NotAuthorized", fault.Subcodes)
	}

	if !errors.Is(err, originsoap.ErrAuthenticationFailed) {
		t.Errorf("errors.Is(err, ErrAuthenticationFailed) = false, err = %v", err)
	}
}

func TestUnhandledActionFaultIsActionNotSupported(t *testing.T) {
	err := callHandler(t, NewHandler("", ""), "", "")

	var fault *originsoap.FaultError
	if !errors.As(err, &fault) {
		t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
	}

	if !fault.HasSubcode("ter:ActionNotSupported") {
		t.Errorf("Subcodes = %q, want ter:ActionNotSupported", fault.Subcodes)
	}

	if errors.Is(err, originsoap.ErrAuthenticationFailed) {
		t.Errorf("errors.Is(err, ErrAuthenticationFailed) = true, err = %v", err)
	}
}

// TestFaultBindsTerPrefix checks the ter prefix a subcode uses is declared, so
// a namespace-aware client can resolve the QName.
func TestFaultBindsTerPrefix(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler("", "").sendFault(w, "Sender", "ter:NotAuthorized", "Authentication failed", "")

	if body := w.Body.String(); !strings.Contains(body, `xmlns:ter="http://www.onvif.org/ver10/error"`) {
		t.Errorf("fault does not bind the ter prefix:\n%s", body)
	}
}

func TestFaultWithoutSubcodeOmitsIt(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler("", "").sendFault(w, "Receiver", "", "Handler error", "boom")

	if body := w.Body.String(); strings.Contains(body, "Subcode") || strings.Contains(body, "xmlns:ter") {
		t.Errorf("fault without a subcode carries one:\n%s", body)
	}
}
