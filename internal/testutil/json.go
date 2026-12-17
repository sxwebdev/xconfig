package testutil

import "encoding/json/v2"

// UnmarshalJSON adapts json/v2 to the two-argument loader callback.
func UnmarshalJSON(data []byte, target any) error {
	return json.Unmarshal(data, target)
}
