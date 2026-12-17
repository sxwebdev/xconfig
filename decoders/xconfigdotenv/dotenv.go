package xconfigdotenv

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/joho/godotenv"
)

// Decoder parses .env and places values into an arbitrary Go struct.
type Decoder struct{}

// New creates a new Decoder.
func New() *Decoder { return &Decoder{} }

// Format returns the decoder format.
func (d *Decoder) Format() string {
	return "env"
}

// Unmarshal parses []byte (.env format) and fills v – a pointer to a struct.
func (d *Decoder) Unmarshal(data []byte, v any) error {
	// 1) Parse .env → map[string]string
	flatMap, err := godotenv.UnmarshalBytes(data)
	if err != nil {
		return err
	}

	// 2) Verify that v is a non-nil pointer to a struct
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("xconfigdotenv: Unmarshal: v must be a non-nil pointer to a struct, got %T", v)
	}
	elem := rv.Elem()
	if elem.Kind() != reflect.Struct {
		return fmt.Errorf("xconfigdotenv: Unmarshal: v must point to a struct, got pointer to %s", elem.Kind())
	}

	// 3) For each key from .env, parse the string into the target field
	for rawKey, rawVal := range flatMap {
		parts := strings.Split(rawKey, "_")
		if len(parts) == 0 {
			continue
		}
		if err := assignValue(elem, parts, rawVal); err != nil {
			return fmt.Errorf("xconfigdotenv: Unmarshal: key %q: %w", rawKey, err)
		}
	}

	return nil
}

// assignValue tries to place rawVal (string) into field v (reflect.Value of a struct)
func assignValue(v reflect.Value, parts []string, rawVal string) error {
	// Iterate over all prefixes from longest to shortest
	for prefixLen := len(parts); prefixLen >= 1; prefixLen-- {
		prefixJoined := strings.Join(parts[:prefixLen], "_")
		normalizedPrefix := normalize(prefixJoined)

		for field, fieldVal := range v.Fields() {
			// normalize the field name and its type name
			fieldNameNorm := normalize(field.Name)
			fieldTypeNameNorm := normalize(field.Type.Name())

			// if neither the field name nor its type name matches normalizedPrefix, skip it
			envTagNorm := normalize(field.Tag.Get("env"))
			if fieldNameNorm != normalizedPrefix && fieldTypeNameNorm != normalizedPrefix && envTagNorm != normalizedPrefix {
				continue
			}

			// The dotenv decoder also supports addressable private fields.
			if !fieldVal.CanSet() && fieldVal.CanAddr() {
				fieldVal = reflect.NewAt(fieldVal.Type(), unsafe.Pointer(fieldVal.UnsafeAddr())).Elem()
			}
			leftover := parts[prefixLen:] // segments "after" the current prefix

			// 1) If leftover is empty, this is a "leaf" field: a basic type or a pointer to a basic type
			if len(leftover) == 0 {
				return setBasicValue(fieldVal, rawVal)
			}

			// 2) Otherwise descend further or place into a container
			switch fieldVal.Kind() {
			case reflect.Pointer:
				// Pointer: if nil – create a new one; then expect a struct and recurse into it
				if fieldVal.IsNil() {
					newPtr := reflect.New(fieldVal.Type().Elem())
					fieldVal.Set(newPtr)
				}
				elem := fieldVal.Elem()
				if elem.Kind() == reflect.Struct {
					return assignValue(elem, leftover, rawVal)
				}
				return fmt.Errorf("cannot descend into pointer field %q (kind %s), leftover %v", field.Name, elem.Kind(), leftover)

			case reflect.Struct:
				// Nested struct – recurse into it
				return assignValue(fieldVal, leftover, rawVal)

			case reflect.Map:
				// Map: join leftover to form the key; rawVal is the value
				if fieldVal.IsNil() { // initialize if needed
					newMap := reflect.MakeMap(fieldVal.Type())
					fieldVal.Set(newMap)
				}
				mapKey := strings.Join(leftover, "_")
				return setMapValue(fieldVal, mapKey, rawVal)

			case reflect.Slice:
				// Slice: leftover[0] is the index (number), leftover[1:] is nesting inside the element (if any)
				idxStr := leftover[0]
				ix, err := strconv.Atoi(idxStr)
				// Check both the length increment and the backing array size.
				size := max(1, fieldVal.Type().Elem().Size())
				if err != nil || ix < 0 || uintptr(ix) >= math.MaxInt/size {
					return fmt.Errorf("invalid slice index %q for field %q", idxStr, field.Name)
				}
				if ix >= fieldVal.Len() {
					newSlice := reflect.MakeSlice(fieldVal.Type(), ix+1, ix+1)
					reflect.Copy(newSlice, fieldVal)
					fieldVal.Set(newSlice)
				}
				// Get the element
				elemVal := fieldVal.Index(ix)
				// If there is nesting after the index
				if len(leftover) > 1 {
					switch elemVal.Kind() {
					case reflect.Pointer:
						if elemVal.IsNil() {
							newPtr := reflect.New(elemVal.Type().Elem())
							elemVal.Set(newPtr)
						}
						if elemVal.Elem().Kind() != reflect.Struct {
							return fmt.Errorf("cannot descend into slice element %s for field %q", elemVal.Type(), field.Name)
						}
						return assignValue(elemVal.Elem(), leftover[1:], rawVal)
					case reflect.Struct:
						return assignValue(elemVal, leftover[1:], rawVal)
					default:
						return fmt.Errorf("cannot descend into slice element kind %s for field %q", elemVal.Kind(), field.Name)
					}
				}
				// Otherwise – just assign the basic value to the element
				return setBasicValue(elemVal, rawVal)

			default:
				// Not a container, but leftover is non-empty – invalid nesting
				return fmt.Errorf("cannot descend into field %q (kind %s), leftover %v", field.Name, fieldVal.Kind(), leftover)
			}
		}
	}

	// No prefix matched – just ignore this key
	return nil
}

// setBasicValue converts the rawVal string into the basic type fieldVal.Type()
func setBasicValue(fieldVal reflect.Value, rawVal string) error {
	// Special case: time.Duration
	if fieldVal.Type() == reflect.TypeFor[time.Duration]() {
		dur, err := time.ParseDuration(rawVal)
		if err != nil {
			return fmt.Errorf("cannot parse %q as Duration: %w", rawVal, err)
		}
		fieldVal.Set(reflect.ValueOf(dur))
		return nil
	}

	ft := fieldVal.Type()
	kind := ft.Kind()

	var cv reflect.Value
	switch kind {
	case reflect.String:
		cv = reflect.ValueOf(rawVal).Convert(ft)
	case reflect.Bool:
		b, err := strconv.ParseBool(rawVal)
		if err != nil {
			return fmt.Errorf("cannot parse %q as bool: %w", rawVal, err)
		}
		cv = reflect.ValueOf(b).Convert(ft)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(rawVal, 10, ft.Bits())
		if err != nil {
			return fmt.Errorf("cannot parse %q as int: %w", rawVal, err)
		}
		cv = reflect.ValueOf(i).Convert(ft)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(rawVal, 10, ft.Bits())
		if err != nil {
			return fmt.Errorf("cannot parse %q as uint: %w", rawVal, err)
		}
		cv = reflect.ValueOf(u).Convert(ft)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(rawVal, ft.Bits())
		if err != nil {
			return fmt.Errorf("cannot parse %q as float: %w", rawVal, err)
		}
		cv = reflect.ValueOf(f).Convert(ft)
	case reflect.Complex64, reflect.Complex128:
		c, err := strconv.ParseComplex(rawVal, ft.Bits())
		if err != nil {
			return fmt.Errorf("cannot parse %q as complex: %w", rawVal, err)
		}
		cv = reflect.ValueOf(c).Convert(ft)
	case reflect.Pointer:
		// pointer: if nil – create it, then recursively write inside
		if fieldVal.IsNil() {
			newPtr := reflect.New(ft.Elem())
			fieldVal.Set(newPtr)
		}
		return setBasicValue(fieldVal.Elem(), rawVal)
	default:
		return fmt.Errorf("unsupported kind %s for value %q", kind, rawVal)
	}

	fieldVal.Set(cv)
	return nil
}

// setMapValue puts rawVal (string) into map[string]X
func setMapValue(mapVal reflect.Value, mapKey, rawVal string) error {
	keyType := mapVal.Type().Key()
	valType := mapVal.Type().Elem()

	// Only string keys are supported
	if keyType.Kind() != reflect.String {
		return fmt.Errorf("unsupported map key type %s; only string keys allowed", keyType.Kind())
	}

	// Convert rawVal to the valType
	var cv reflect.Value
	if valType.Kind() == reflect.Interface && valType.NumMethod() == 0 {
		cv = reflect.ValueOf(rawVal)
	} else {
		tmp := reflect.New(valType).Elem()
		if err := setBasicValue(tmp, rawVal); err != nil {
			return err
		}
		cv = tmp
	}

	mapVal.SetMapIndex(reflect.ValueOf(mapKey).Convert(keyType), cv)
	return nil
}

// normalize removes all '_' and lowercases the string
func normalize(s string) string {
	s = strings.ToLower(s)
	return strings.ReplaceAll(s, "_", "")
}
