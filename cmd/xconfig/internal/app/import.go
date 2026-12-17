package app

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/joho/godotenv"
)

var (
	errImport = errors.New("invalid input file, duplicate key or missing selection")
	validName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_.-]{0,254}$")
)

// Preserve the original digits when importing numbers into string secrets.
// Decoding them into float64 would round integers above 2^53.
var importNumbers = json.WithUnmarshalers(json.UnmarshalFromFunc(
	func(dec *jsontext.Decoder, dst *any) error {
		if dec.PeekKind() != '0' {
			return errors.ErrUnsupported
		}
		raw, err := dec.ReadValue()
		if err == nil {
			*dst = string(raw)
		}
		return err
	},
))

func readFile(path string, keys []string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errImport
	}
	defer func() { _ = f.Close() }()
	const limit = 8 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) {
		return nil, errImport
	}
	defer clear(b)
	result := map[string]string{}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".env":
		n, e := dotenvAssignments(b)
		if e != nil {
			return nil, e
		}
		result, err = godotenv.UnmarshalBytes(b)
		if len(result) != n {
			return nil, errImport
		}
	case ".json", ".yaml", ".yml":
		var obj map[string]any
		if strings.EqualFold(filepath.Ext(path), ".json") {
			err = json.Unmarshal(b, &obj, importNumbers)
		} else {
			err = yaml.Unmarshal(b, &obj)
		}
		if err != nil {
			return nil, errImport
		}
		err = flatten(result, "", obj)
	default:
		return nil, errImport
	}
	if err != nil || len(result) == 0 {
		return nil, errImport
	}
	for k := range result {
		if !validName.MatchString(k) {
			return nil, errImport
		}
	}
	if len(keys) == 0 {
		return result, nil
	}
	selected := make(map[string]string, len(keys))
	for _, k := range keys {
		v, ok := result[k]
		if !ok {
			return nil, errImport
		}
		selected[k] = v
	}
	return selected, nil
}

func flatten(dst map[string]string, path string, value any) error {
	switch v := value.(type) {
	case map[string]any:
		for k, node := range v {
			if k == "" {
				return errImport
			}
			if err := flatten(dst, join(path, strings.ToUpper(k)), node); err != nil {
				return err
			}
		}
	case []any:
		for i, node := range v {
			if err := flatten(dst, join(path, fmt.Sprint(i)), node); err != nil {
				return err
			}
		}
	case string, bool, float64, uint64, int64, int:
		if _, ok := dst[path]; ok {
			return errImport
		}
		dst[path] = fmt.Sprint(v)
	default:
		return errImport
	}
	return nil
}

func join(prefix, part string) string {
	if prefix == "" {
		return part
	}
	return prefix + "_" + part
}

// godotenv keeps the last occurrence. Count logical assignments as well so
// a repeated key cannot silently replace an earlier value during migration.
func dotenvAssignments(b []byte) (int, error) {
	var count int
	var quote byte
	for line := range bytes.Lines(b) {
		s := bytes.TrimSpace(line)
		if quote == 0 {
			if len(s) == 0 || s[0] == '#' {
				continue
			}
			pos := bytes.IndexAny(s, "=:")
			if pos <= 0 {
				return 0, errImport
			}
			count++
			s = bytes.TrimSpace(s[pos+1:])
			if len(s) == 0 || s[0] != '\'' && s[0] != '"' {
				continue
			}
			quote = s[0]
			s = s[1:]
		}
		for i, c := range s {
			if c != quote || i > 0 && s[i-1] == '\\' {
				continue
			}
			tail := bytes.TrimSpace(s[i+1:])
			if len(tail) != 0 && tail[0] != '#' {
				return 0, errImport
			}
			quote = 0
			break
		}
	}
	if quote != 0 {
		return 0, errImport
	}
	return count, nil
}
