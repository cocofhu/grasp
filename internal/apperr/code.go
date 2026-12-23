package apperr

import "slices"

// Codes returns the stable codes that must have translations.
func Codes() []string {
	values := make([]string, len(codes))
	for i, code := range codes {
		values[i] = string(code)
	}
	return values
}

// Registered reports whether code belongs to the browser error catalog.
func Registered(code Code) bool { return slices.Contains(codes, code) }
