package tool

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ExactJSONInt reads a number decoded with UseNumber. Shift the decimal point only
// when the result is an exact integer. Never round through float64 or
// allocate a buffer proportional to an untrusted exponent.
func ExactJSONInt(n json.Number) (int, error) {
	raw := n.String()
	if !strings.ContainsAny(raw, ".eE") {
		return strconv.Atoi(raw)
	}

	mantissa, exponent := raw, "0"
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		mantissa, exponent = raw[:i], raw[i+1:]
	}
	unsigned, negative := strings.CutPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(unsigned, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, nil
	}

	// At the minimum exponent the last nonzero digit is in the units
	// position. Bound further shifts by the width of a signed integer.
	significant := strings.TrimRight(digits, "0")
	minExponent := len(fraction) - (len(digits) - len(significant))
	const maxDigits = len("9223372036854775807")
	exp, err := strconv.Atoi(exponent)
	if err != nil || exp < minExponent || exp > minExponent+maxDigits-len(significant) {
		return 0, strconv.ErrRange
	}
	digits = significant + strings.Repeat("0", exp-minExponent)
	if negative {
		digits = "-" + digits
	}
	return strconv.Atoi(digits)
}
