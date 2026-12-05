package prompts

import (
	"github.com/cocofhu/grasp/internal/lang"
)

// Error is an error whose message is a catalog entry, so whoever shows it can
// render it in its reader's language. Error keeps the Chinese fallback for
// legacy callers such as writeSecretsKeyErr, which returns it directly.
// Logs should render with Message(lang.EN, err), records with their own language.
type Error struct {
	Key  Key
	Args Args
}

// NewError returns a catalog error. Error-valued args are wrapped: errors.Is
// and errors.As see through them.
func NewError(key Key, args Args) error {
	return &Error{Key: key, Args: args}
}

func (e *Error) Error() string { return e.Text(lang.Default) }

// Text renders the error in language l.
func (e *Error) Text(l lang.Tag) string {
	return Text(l, e.Key, e.Args)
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

// Message renders a catalog error and its wrapping context in the reader's language.
func Message(l lang.Tag, err error) string {
	return lang.Message(l, err)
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
		case lang.Localized:
			v = x.Text(l)
		}
		out[k] = v
	}
	return out
}
