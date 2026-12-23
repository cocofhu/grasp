package i18n

import (
	"errors"
	"fmt"
	"testing"
	"testing/fstest"
)

func TestErrorRendersPerLanguage(t *testing.T) {

	fsys := fstest.MapFS{
		"locales/zh-CN/e.json": {Data: []byte(`{"outer": "解析失败: {{.Err}}", "inner": "{{.Field}} 不能为空"}`)},
		"locales/en/e.json":    {Data: []byte(`{"outer": "parse failed: {{.Err}}", "inner": "{{.Field}} must not be empty"}`)},
	}
	cat := MustLoad(fsys)

	inner := NewError(cat.Key("e.inner"), Args{"Field": "summary"})
	outer := NewError(cat.Key("e.outer"), Args{"Err": inner})
	if got, want := outer.Error(), "解析失败: summary 不能为空"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := Message(EN, outer), "parse failed: summary must not be empty"; got != want {
		t.Errorf("Message(en) = %q, want %q", got, want)
	}
	if !errors.Is(outer, inner) {
		t.Error("errors.Is must see the wrapped catalog error")
	}

	cause := errors.New("unexpected EOF")
	wrapped := NewError(cat.Key("e.outer"), Args{"Err": cause})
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
		{NewError(cat.Key("e.outer"), Args{"Err": context}), "parse failed: validate: summary must not be empty (field 1)"},
		{errors.Join(context, cause), "validate: summary must not be empty (field 1)\nunexpected EOF"},
		{fmt.Errorf("%w / %w", inner, NewError(cat.Key("e.inner"), Args{"Field": "name"})), "summary must not be empty / name must not be empty"},
		{fmt.Errorf("%[2]w / %[1]w", inner, cause), "unexpected EOF / summary must not be empty"},
		{errors.Join(errors.New(inner.Error()), inner), inner.Error() + "\nsummary must not be empty"},
		{fmt.Errorf("original %s: %w", inner, inner), "original " + inner.Error() + ": summary must not be empty"},
		{fmt.Errorf("read: %w", cause), "read: unexpected EOF"},
	} {
		if got := Message(EN, tc.err); got != tc.want {
			t.Errorf("Message(en, %v) = %q, want %q", tc.err, got, tc.want)
		}
		if got := Message(ZH, tc.err); got != tc.err.Error() {
			t.Errorf("Message(zh, %v) = %q", tc.err, got)
		}
	}
}

func TestBoundedMessage(t *testing.T) {
	err := errors.New("a例如")
	if BoundedMessage(EN, err, 3) != "a" || BoundedMessage(EN, err, 4) != "a例" || BoundedMessage(ZH, err, 0) != "" || BoundedMessage(EN, nil, 40) != "" || BoundedMessage(EN, err, 7) != err.Error() {
		t.Fatal("bounded text split a rune or exceeded the limit")
	}
}
