package prompts

import (
	"errors"

	"github.com/cocofhu/grasp/internal/lang"
)

// Error is an error whose message is a catalog entry, so whoever shows it can
// render it in its reader's language. Error renders the default language, the
// text logs, stored records and existing API responses carry.
type Error struct {
	Key  Key
	Args Args
}

// NewError returns a catalog error. Error-valued args are wrapped: errors.Is
// and errors.As see through them, and Message renders them in the same
// language as the entry.
func NewError(key Key, args Args) error {
	return &Error{Key: key, Args: args}
}

func (e *Error) Error() string { return e.Text(lang.ZH) }

// Text renders the error in language l.
func (e *Error) Text(l lang.Tag) string {
	return Text(l, e.Key, localizedArgs(l, e.Args))
}

func (e *Error) Unwrap() []error {
	var out []error
	for _, v := range e.Args {
		if err, ok := v.(error); ok {
			out = append(out, err)
		}
	}
	return out
}

// Message renders err in language l when it is a catalog error, and returns
// its plain message otherwise.
func Message(l lang.Tag, err error) string {
	var e *Error
	if errors.As(err, &e) && error(e) == err {
		return e.Text(l)
	}
	return err.Error()
}

// Localized is an argument that renders itself in the reader's language.
type Localized interface {
	Text(l lang.Tag) string
}

func localizedArgs(l lang.Tag, args Args) Args {
	if len(args) == 0 {
		return args
	}
	out := make(Args, len(args))
	for k, v := range args {
		switch x := v.(type) {
		case error:
			v = Message(l, x)
		case Localized:
			v = x.Text(l)
		}
		out[k] = v
	}
	return out
}
