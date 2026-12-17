package flat

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
)

// Sensitive reports presence of a secret tag, including on scalar maps.
func Sensitive(f Field) bool {
	_, ok := f.FieldType().Tag.Lookup("secret")
	return ok
}

// Clear resets a field, including the backing map entry of a copied value.
func Clear(f Field) error {
	v := f.FieldValue()
	if !v.CanSet() {
		return ErrUnexpectedType
	}
	v.SetZero()
	if entry, ok := f.(*field); ok && entry.mapSync != nil {
		entry.mapSync()
	}
	return nil
}

// ExpandSelectedContainers filters external keys before expansion. Only keys that can
// address a selected leaf may create a container. Limit sparse slice allocations.
func ExpandSelectedContainers(conf any, prefix string, keys []string, selectField func(reflect.StructField) bool) (map[string]string, error) {
	rv, err := unwrap(conf)
	if err != nil {
		return nil, err
	}
	var out []string
	var walk func(reflect.Type, string, bool, string, int) (bool, error)
	walk = func(t reflect.Type, parent string, inside bool, key string, depth int) (bool, error) {
		if depth > 64 {
			return false, errors.New("flat: excessive nesting")
		}
		for f := range t.Fields() {
			if !f.IsExported() {
				continue
			}
			name := computeFieldEnv(parent, f, prefix, inside)
			switch f.Type.Kind() {
			case reflect.Struct:
				if ok, err := walk(f.Type, name, inside, key, depth+1); ok || err != nil {
					return ok, err
				}
			case reflect.Slice, reflect.Map:
				elem := f.Type.Elem()
				if elem.Kind() == reflect.Pointer {
					elem = elem.Elem()
				}
				leaf := elem.Kind() != reflect.Struct || implementsTextUnmarshaler(f.Type.Elem())
				if leaf && f.Type.Kind() == reflect.Slice {
					if inside && key == name && selectField(f) {
						return true, nil
					}
					continue
				}
				rest, ok := strings.CutPrefix(key, name+"_")
				if !ok || rest == "" {
					continue
				}
				if leaf {
					if f.Type.Kind() == reflect.Map && selectField(f) {
						return true, nil
					}
					continue
				}
				if f.Type.Kind() == reflect.Slice {
					index, _, found := strings.Cut(rest, "_")
					if !found {
						continue
					}
					if _, err := strconv.ParseUint(index, 10, 64); err != nil {
						continue
					}
					ok, err := walk(elem, name+"_"+index, true, key, depth+1)
					if ok || err != nil {
						return ok, err
					}
				} else {
					for {
						before, _, found := strings.CutLast(rest, "_")
						if !found || before == "" {
							break
						}
						rest = before
						if ok, err := walk(elem, name+"_"+rest, true, key, depth+1); ok || err != nil {
							return ok, err
						}
					}
				}
			default:
				if inside && key == name && selectField(f) {
					return true, nil
				}
			}
		}
		return false, nil
	}
	for _, k := range keys {
		ok, err := walk(rv.Type(), "", false, k, 0)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, k)
		}
	}
	return expansion{protected: true}.expand(conf, prefix, out)
}
