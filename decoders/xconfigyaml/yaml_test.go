package xconfigyaml

import (
	"strings"
	"testing"
)

func TestUnmarshalOmitsSourceFromErrors(t *testing.T) {
	const secret = "audit-fake-config-token"
	for name, input := range map[string]string{
		"unterminated quoted scalar": "token: \"" + secret + "\n",
		"duplicate key":              secret + ": 1\n" + secret + ": 2\n",
	} {
		t.Run(name, func(t *testing.T) {
			var out map[string]any
			err := New().Unmarshal([]byte(input), &out)
			if err == nil || !strings.Contains(err.Error(), "invalid YAML at line") {
				t.Fatalf("want YAML error with a location, got %v", err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Error("YAML error contains input data")
			}
		})
	}
}
