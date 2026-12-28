package tool

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestExactJSONInt(t *testing.T) {
	for raw, want := range map[json.Number]int{
		"2.0": 2, "2e1": 20, "8E+3": 8000, "0.08e5": 8000,
		"200.000e-2": 2, "-2.50e1": -25, "0e999999999999999999999": 0,
		json.Number(strconv.Itoa(math.MaxInt) + ".0"):           math.MaxInt,
		json.Number(strconv.Itoa(math.MinInt) + "0e-1"):         math.MinInt,
		json.Number("2" + strings.Repeat("0", 1024) + "e-1024"): 2,
	} {
		if got, err := ExactJSONInt(raw); err != nil || got != want {
			t.Errorf("integer %s = %d, %v, want %d", raw, got, err, want)
		}
	}
	for _, raw := range []json.Number{
		"2.0000000000000000001", "79999999999999999999e-16", "2e-1",
		"9223372036854775808.0", "-9223372036854775809.0", "1e1000000000",
		"1e9223372036854775807", "1e-9223372036854775808", "1e999999999999999999999",
	} {
		if got, err := ExactJSONInt(raw); err == nil {
			t.Errorf("accepted %s as %d", raw, got)
		}
	}
}
