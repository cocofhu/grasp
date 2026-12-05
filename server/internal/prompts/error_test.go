package prompts

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestErrorRendersPerLanguage(t *testing.T) {
	restore := catalogs
	t.Cleanup(func() { catalogs = restore })
	fsys := fstest.MapFS{
		"locales/zh-CN/e.json": {Data: []byte(`{"outer": "解析失败: {{.Err}}", "inner": "{{.Field}} 不能为空"}`)},
		"locales/en/e.json":    {Data: []byte(`{"outer": "parse failed: {{.Err}}", "inner": "{{.Field}} must not be empty"}`)},
	}
	var err error
	catalogs, err = load(fs.FS(fsys))
	if err != nil {
		t.Fatal(err)
	}

	inner := NewError("e.inner", Args{"Field": "summary"})
	outer := NewError("e.outer", Args{"Err": inner})
	if got, want := outer.Error(), "解析失败: summary 不能为空"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := Message(lang.EN, outer), "parse failed: summary must not be empty"; got != want {
		t.Errorf("Message(en) = %q, want %q", got, want)
	}
	if !errors.Is(outer, inner) {
		t.Error("errors.Is must see the wrapped catalog error")
	}

	cause := errors.New("unexpected EOF")
	wrapped := NewError("e.outer", Args{"Err": cause})
	if got, want := wrapped.Error(), fmt.Sprintf("解析失败: %v", cause); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(wrapped, cause) {
		t.Error("errors.Is must see a wrapped plain error")
	}

	plain := fmt.Errorf("context: %w", inner)
	if got := Message(lang.EN, plain); got != plain.Error() {
		t.Errorf("a non-catalog error keeps its own message, got %q", got)
	}
}
