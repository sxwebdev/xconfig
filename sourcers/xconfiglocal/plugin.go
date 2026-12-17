package xconfiglocal

import (
	"context"
	"encoding"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/sxwebdev/xconfig/flat"
	"github.com/sxwebdev/xconfig/plugins"
)

var (
	_ plugins.Walker         = (*LocalPlugin)(nil)
	_ plugins.Visitor        = (*LocalPlugin)(nil)
	_ plugins.Refreshable    = (*LocalPlugin)(nil)
	_ plugins.SecretProvider = (*LocalPlugin)(nil)
)

// SecretValueError retains the field and the category, never the source value.
type SecretValueError struct {
	FieldName, Key string
	Reason         error
}

func (e *SecretValueError) Error() string {
	return fmt.Sprintf("%v for field %s (key %s)", e.Reason, e.FieldName, e.Key)
}
func (e *SecretValueError) Unwrap() error { return e.Reason }

type PluginOption func(*LocalPlugin)

func WithOptionalKeys(keys ...string) PluginOption {
	return func(p *LocalPlugin) {
		for _, k := range keys {
			p.optional[k] = true
		}
	}
}
func WithAllFields() PluginOption { return func(p *LocalPlugin) { p.all = true } }
func WithEnvPrefix(prefix string) PluginOption {
	return func(p *LocalPlugin) { p.prefix = prefix; p.explicitPrefix = true }
}

type LocalPlugin struct {
	client         *Client
	ctx            context.Context
	conf           any
	optional       map[string]bool
	all            bool
	prefix         string
	explicitPrefix bool
}

func (c *Client) Plugin(ctx context.Context, opts ...PluginOption) *LocalPlugin {
	p := &LocalPlugin{client: c, ctx: ctx, optional: make(map[string]bool)}
	for _, opt := range opts {
		opt(p)
	}
	return p
}
func (p *LocalPlugin) ProtectAllFields() bool { return p.all }
func (p *LocalPlugin) SetEnvPrefix(prefix string) {
	if !p.explicitPrefix {
		p.prefix = prefix
	}
}
func (p *LocalPlugin) Walk(conf any) error { p.conf = conf; return nil }
func (p *LocalPlugin) Visit(fields flat.Fields) error {
	for _, f := range fields {
		if p.all || flat.Sensitive(f) {
			f.Meta()["secret"] = "true"
		}
	}
	return nil
}

func (p *LocalPlugin) Parse() error {
	_, err := p.apply(p.ctx, p.conf)
	return err
}

func (p *LocalPlugin) Refresh(ctx context.Context, target any) (plugins.RefreshOutcome, error) {
	return p.apply(ctx, target)
}

func (p *LocalPlugin) apply(ctx context.Context, target any) (plugins.RefreshOutcome, error) {
	var result plugins.RefreshOutcome
	byKey := map[string]flat.Field{}
	values, err := p.client.fetch(ctx, func(catalog []string) ([]string, error) {
		names, err := flat.ExpandSelectedContainers(target, p.prefix, catalog, func(f reflect.StructField) bool {
			_, ok := f.Tag.Lookup("secret")
			return ok || p.all
		})
		if err != nil {
			return nil, err
		}
		fields, err := flat.View(target)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			if !p.all && !flat.Sensitive(f) {
				continue
			}
			k := names[f.Name()]
			if k == "" {
				k = flat.MakeEnvName(p.prefix, f.EnvName())
			}
			if alias, _ := f.Tag("secret"); alias != "" && alias != "true" {
				k = alias
			}
			if !keyName.MatchString(k) || byKey[k] != nil {
				return nil, ErrInvalidConfig
			}
			byKey[k] = f
		}
		return slices.Sorted(maps.Keys(byKey)), nil
	})
	if err != nil {
		return result, err
	}
	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		f := byKey[k]
		var changed bool
		if values[k] == "" {
			if !p.optional[k] {
				return result, &SecretValueError{f.Name(), k, ErrSecretNotFound}
			}
			changed = !f.IsZero()
			err = flat.Clear(f)
		} else {
			if !supported(f.FieldValue().Type()) {
				return result, &SecretValueError{f.Name(), k, ErrInvalidValue}
			}
			changed, err = f.SetChanged(values[k])
		}
		if err != nil {
			return result, &SecretValueError{f.Name(), k, ErrInvalidValue}
		}
		if changed {
			result.Changes = append(result.Changes, plugins.FieldChange{FieldName: f.Name()})
		}
	}
	return result, nil
}

// flat.Field historically ignores unsupported assignments. Secret loading
// must reject them instead of retaining a previous (possibly public) value.
func supported(t reflect.Type) bool {
	if t.Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return true
	}
	if t.Kind() == reflect.Slice {
		t = t.Elem()
		if t.Kind() == reflect.Bool {
			return false
		}
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}
