// Package xconfigjson decodes JSON configuration files with encoding/json/v2.
package xconfigjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
)

// JSON v2 has no default representation for time.Duration. Config files
// express durations as integer nanoseconds.
var durationNanos = json.WithUnmarshalers(json.UnmarshalFromFunc(
	func(dec *jsontext.Decoder, d *time.Duration) error {
		return json.UnmarshalDecode(dec, (*int64)(d))
	},
))

// Decoder decodes JSON v2 with numeric durations.
type Decoder struct{}

// New creates a JSON decoder.
func New() *Decoder { return &Decoder{} }

// Format returns the decoder format.
func (d *Decoder) Format() string { return "json" }

// Unmarshal adapts json.Unmarshal to the loader's two-argument callback.
func (d *Decoder) Unmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v, durationNanos)
}
