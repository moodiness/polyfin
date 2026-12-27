package stremio

import (
	"bytes"
	"encoding/json"
)

// resourceStatus reads only explicit failures at the top level. An addon
// may send a usable list along with warnings from its own providers. Keep
// that list. Never put the provider's error text in an error or the log.
type resourceStatus struct {
	Error   json.RawMessage `json:"error"`
	Errors  json.RawMessage `json:"errors"`
	Success json.RawMessage `json:"success"`
}

func (s resourceStatus) failed() bool {
	return string(s.Success) == "false" || hasError(s.Error) || hasError(s.Errors)
}

func hasError(value json.RawMessage) bool {
	switch string(value) {
	case "", "null", "false", "0", `""`:
		return false
	}
	// json.Unmarshal has already checked the syntax.
	if value[0] == '[' || value[0] == '{' {
		return len(bytes.TrimSpace(value[1:len(value)-1])) != 0
	}
	return true
}
