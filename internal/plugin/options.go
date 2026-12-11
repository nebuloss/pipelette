package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
)

// DecodeOptions decodes an extension's raw options into v strictly
// (unknown fields are errors). Empty or null options leave v untouched,
// so v should hold the defaults.
func DecodeOptions(raw json.RawMessage, v any) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the options object")
	}
	return nil
}
