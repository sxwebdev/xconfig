package xconfigyaml

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
)

// Decoder of YAML files.
type Decoder struct{}

// New yaml decoder.
func New() *Decoder { return &Decoder{} }

// Format of the decoder.
func (d *Decoder) Format() string {
	return "yaml"
}

// Unmarshal decodes the given data into v. Errors report the location of invalid
// YAML without including source text or values, which may contain secrets.
func (d *Decoder) Unmarshal(data []byte, v any) error {
	err := yaml.Unmarshal(data, v)
	if err == nil {
		return nil
	}

	if yamlErr, ok := errors.AsType[yaml.Error](err); ok {
		if tok := yamlErr.GetToken(); tok != nil && tok.Position != nil {
			return fmt.Errorf("invalid YAML at line %d, column %d", tok.Position.Line, tok.Position.Column)
		}
	}
	return errors.New("invalid YAML")
}
