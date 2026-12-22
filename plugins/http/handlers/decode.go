package handlers

import (
	"encoding/json"
	"io"
)

// decodeObject accepts one non-null settings object with known fields.
func decodeObject[T any](r io.Reader) (*T, bool) {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	var body *T
	if err := decoder.Decode(&body); err != nil || body == nil {
		return nil, false
	}
	return body, decoder.Decode(new(any)) == io.EOF
}
