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

	context := fmt.Errorf("validate: %w (field 1)", inner)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context, "validate: summary must not be empty (field 1)"},
		{fmt.Errorf("save: %w", context), "save: validate: summary must not be empty (field 1)"},
		{NewError("e.outer", Args{"Err": context}), "parse failed: validate: summary must not be empty (field 1)"},
		{errors.Join(context, cause), "validate: summary must not be empty (field 1)\nunexpected EOF"},
		{fmt.Errorf("%w / %w", inner, NewError("e.inner", Args{"Field": "name"})), "summary must not be empty / name must not be empty"},
		{fmt.Errorf("%[2]w / %[1]w", inner, cause), "unexpected EOF / summary must not be empty"},
		{errors.Join(errors.New(inner.Error()), inner), inner.Error() + "\nsummary must not be empty"},
		{fmt.Errorf("original %s: %w", inner, inner), "original " + inner.Error() + ": summary must not be empty"},
		{fmt.Errorf("read: %w", cause), "read: unexpected EOF"},
	} {
		if got := Message(lang.EN, tc.err); got != tc.want {
			t.Errorf("Message(en, %v) = %q, want %q", tc.err, got, tc.want)
		}
		if got := Message(lang.ZH, tc.err); got != tc.err.Error() {
			t.Errorf("Message(zh, %v) = %q", tc.err, got)
		}
	}
}
