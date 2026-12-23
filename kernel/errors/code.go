package apperr

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type definition struct {
	id   string
	kind Kind
}

type registry struct {
	mu     sync.RWMutex
	byCode map[Code]definition
	byID   map[string]Code
}

var (
	definitions = registry{byCode: make(map[Code]definition), byID: make(map[string]Code)}
	validCode   = regexp.MustCompile("^[a-z][a-z0-9_]*$")
	validID     = regexp.MustCompile(`^[A-Z][a-zA-Z0-9]*\.[A-Z][a-zA-Z0-9]*$`)
)

// MustRegister adds the immutable metadata of a generated plugin constant.
// Only linked catalogs participate. Conflicts are programming errors.
func MustRegister(code Code, id string, kind Kind) {
	if strings.HasPrefix(id, "Kernel.") {
		panic("reserved error ID: " + id)
	}
	register(code, id, kind)
}

func register(code Code, id string, kind Kind) {
	definitions.add(code, id, kind)
}

func (r *registry) add(code Code, id string, kind Kind) {
	if (string(code) != id && !validCode.MatchString(string(code))) || !validID.MatchString(id) || !kind.valid() {
		panic("invalid error declaration: " + id)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byCode[code]; ok {
		panic("duplicate error code: " + string(code))
	}
	if _, ok := r.byID[id]; ok {
		panic("duplicate error ID: " + id)
	}
	r.byCode[code] = definition{id, kind}
	r.byID[id] = code
}

func (c Code) definition() definition {
	definitions.mu.RLock()
	defer definitions.mu.RUnlock()
	return definitions.byCode[c]
}

// ID returns the owner-qualified identifier, or an empty string for an unknown code.
func (c Code) ID() string { return c.definition().id }

// Kind returns the general category, or the zero value for an unknown code.
func (c Code) Kind() Kind { return c.definition().kind }

// Codes lists the wire values registered in this executable.
func Codes() []string {
	definitions.mu.RLock()
	defer definitions.mu.RUnlock()
	codes := make([]string, 0, len(definitions.byCode))
	for code := range definitions.byCode {
		codes = append(codes, string(code))
	}
	slices.Sort(codes)
	return codes
}

// Registered reports whether a linked catalog declares code.
func Registered(code Code) bool { return code.ID() != "" }

// A private errors.Is target lets wrappers and errors.Join retain all causes.
type match struct {
	code Code
	kind Kind
}

func (m match) Error() string { return string(m.code) + string(m.kind) }

func (e *Error) Is(target error) bool {
	m, ok := target.(match)
	return ok && e != nil && (len(m.code) != 0 && e.Code == m.code || len(m.kind) != 0 && e.Code.Kind() == m.kind)
}

// IsCode reports whether err or any of its causes has exactly code.
func IsCode(err error, code Code) bool { return errors.Is(err, match{code: code}) }

// IsKind matches errors from any owner in this category, including wrapped causes.
func IsKind(err error, kind Kind) bool { return errors.Is(err, match{kind: kind}) }
