package apperr

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cocofhu/grasp/kernel/i18n"
)

func TestCatalogCodes(t *testing.T) {
	catalog := i18n.MustLoad(fstest.MapFS{
		"locales/en/errors.json":    {Data: []byte(`{"invalid_request_body":"Bad input: {{.Detail}}","private":"Internal"}`)},
		"locales/zh-CN/errors.json": {Data: []byte(`{"invalid_request_body":"输入有误：{{.Detail}}","private":"内部"}`)},
	})
	key := catalog.Key("errors.invalid_request_body")
	cause := errors.New("EOF")
	args := i18n.Args{"Detail": cause}
	failure := APIError(400, key, args)
	if failure.Code != InvalidRequestBody || !errors.Is(failure, cause) || !strings.Contains(failure.Text(i18n.ZH), "EOF") || failure.Response(i18n.EN).Params["detail"] != "EOF" {
		t.Fatalf("rendered = %+v", failure)
	}
	mapped := key.WithCode(string(RequestInvalid))
	if APIError(400, mapped, args).Code != RequestInvalid || key.Code() != "" {
		t.Fatal("explicit code must be local to the derived key")
	}
	if got := FromCatalog(&i18n.Error{Key: mapped, Args: args}, 400); got == nil || got.Code != RequestInvalid || !errors.Is(got, cause) {
		t.Fatalf("mapped error = %v", got)
	}
	private := catalog.Key("errors.private")
	if got := FromCatalog(&i18n.Error{Key: private}, 500); got != nil {
		t.Fatalf("unregistered error exposed: %v", got)
	}
}
