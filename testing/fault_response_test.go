package onviftesting

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/0x524a/onvif-go/internal/soap"
)

func TestGenerateFaultResponseWritesSubcodes(t *testing.T) {
	tests := []struct {
		name         string
		fault        SOAPFault
		wantCode     string
		wantSubcodes []string
		wantAuth     bool
	}{
		{
			name:         "NotAuthorized",
			fault:        FaultNotAuthorized,
			wantCode:     "env:Sender",
			wantSubcodes: []string{"ter:NotAuthorized"},
			wantAuth:     true,
		},
		{
			name:         "nested InvalidArgVal/NoProfile",
			fault:        FaultInvalidToken,
			wantCode:     "env:Sender",
			wantSubcodes: []string{"ter:InvalidArgVal", "ter:NoProfile"},
		},
		{
			name:     "code only",
			fault:    SOAPFault{Code: "env:Receiver", Reason: "boom"},
			wantCode: "env:Receiver",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(GenerateFaultResponse(tt.fault)))
			}))
			defer server.Close()

			client := soap.NewClient(&http.Client{Timeout: 5 * time.Second}, "", "")
			err := client.Call(context.Background(), server.URL, "", struct{}{}, &struct{}{})

			var fault *soap.FaultError
			if !errors.As(err, &fault) {
				t.Fatalf("errors.As(err, *FaultError) = false, err = %v", err)
			}

			if fault.Code != tt.wantCode {
				t.Errorf("Code = %q, want %q", fault.Code, tt.wantCode)
			}

			if !reflect.DeepEqual(fault.Subcodes, tt.wantSubcodes) {
				t.Errorf("Subcodes = %q, want %q", fault.Subcodes, tt.wantSubcodes)
			}

			if got := errors.Is(err, soap.ErrAuthenticationFailed); got != tt.wantAuth {
				t.Errorf("errors.Is(err, ErrAuthenticationFailed) = %v, want %v", got, tt.wantAuth)
			}
		})
	}
}
