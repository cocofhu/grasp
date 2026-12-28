package objectstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func TestConditionalCreateError(t *testing.T) {
	response := func(status int, cause error) error {
		return fmt.Errorf("PUT: %w", &smithyhttp.ResponseError{
			Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}},
			Err:      cause,
		})
	}
	send := &smithyhttp.RequestSendError{Err: fmt.Errorf("signed-url-secret: %w", io.ErrUnexpectedEOF)}
	denied := &smithy.GenericAPIError{Code: "AccessDenied", Message: "secret"}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"lost reply", response(0, send), ErrCreateUncertain},
		{"conflict", response(412, denied), os.ErrExist},
		{"denied", response(403, denied), nil},
		{"response with send cause", response(503, send), nil},
		{"API error", response(0, &smithyhttp.RequestSendError{Err: denied}), nil},
		{"no HTTP wrapper", send, nil},
		{"zero status alone", response(0, errors.New("request send failed")), nil},
		{"cancelled", response(0, &smithyhttp.RequestSendError{Err: context.Canceled}), nil},
		{"expired", response(0, &smithyhttp.RequestSendError{Err: context.DeadlineExceeded}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := createError(t.Context(), tc.err)
			if got == nil || strings.Contains(got.Error(), "secret") ||
				errors.Is(got, ErrCreateUncertain) != (tc.want == ErrCreateUncertain) ||
				errors.Is(got, os.ErrExist) != (tc.want == os.ErrExist) {
				t.Fatalf("unexpected classification: %v", got)
			}
			if tc.want == ErrCreateUncertain && !errors.Is(got, io.ErrUnexpectedEOF) {
				t.Fatal("lost transport cause")
			}
		})
	}
	if errors.Is(createError(cancelled, response(0, send)), ErrCreateUncertain) ||
		errors.Is(storageError("upload", response(0, send)), ErrCreateUncertain) {
		t.Fatal("cancelled or unconditional operation marked uncertain")
	}
}
