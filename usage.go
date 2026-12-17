package xconfig

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/sxwebdev/xconfig/flat"
	"github.com/sxwebdev/xconfig/plugins"
)

const usageTag = "usage"

// Vault fields are private in output even when a service uses the Vault tag
// alone. Keep the local provider's field selection independent of this rule.
func privateField(f flat.Field) bool {
	return flat.Sensitive(f) || f.FieldType().Tag.Get("vault") == "true" || f.Meta()["secret"] != ""
}

func init() {
	plugins.RegisterTag(usageTag)
}

// Usage prints out the current config fields, flags, env vars
// and any other source and setting.
//
// Usage only formats registered field metadata, so it uses its own lock instead
// of the one refresh holds across plugin I/O: it never waits for a refresh
// round-trip and stays callable from a plugin hook.
func (c *config) Usage() (string, error) {
	c.usageMu.Lock()
	defer c.usageMu.Unlock()

	setUsageMeta(c.fields)
	headers := getHeaders(c.fields)

	buf := bytes.NewBuffer(nil)
	w := tabwriter.NewWriter(buf, 0, 0, 4, ' ', 0)
	if _, err := fmt.Fprintf(w, "\nSupported Fields:\n"); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintln(w, strings.ToUpper(strings.Join(headers, "\t"))); err != nil {
		return "", err
	}

	dashes := make([]string, len(headers))
	for i, f := range headers {
		n := max(len(f), 5)
		dashes[i] = strings.Repeat("-", n)
	}
	if _, err := fmt.Fprintln(w, strings.Join(dashes, "\t")); err != nil {
		return "", err
	}

	for _, f := range c.fields {
		if !f.FieldType().IsExported() {
			continue
		}

		values := make([]string, len(headers))
		values[0] = f.Name()
		for i, header := range headers[1:] {
			value := f.Meta()[header]

			if header == "default" {
				value = ""
				if !privateField(f) && f.FieldValue().CanInterface() {
					value = fmt.Sprintf("%v", f.FieldValue().Interface())
				}
			}

			if header == "secret" {
				if privateField(f) {
					value = "✅"
				}
			}

			values[i+1] = value
		}

		if _, err := fmt.Fprintln(w, strings.Join(values, "\t")); err != nil {
			return "", err
		}
	}

	if err := w.Flush(); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func setUsageMeta(fs flat.Fields) {
	for _, f := range fs {
		usage, ok := f.Tag(usageTag)
		if !ok {
			continue
		}

		f.Meta()[usageTag] = usage
	}
}

func getHeaders(fs flat.Fields) []string {
	tagMap := map[string]struct{}{}

	for _, f := range fs {
		for key := range f.Meta() {
			tagMap[key] = struct{}{}
		}
	}

	tags := make([]string, 0, len(tagMap)+2)

	tags = append(tags, "field")

	for key := range tagMap {
		tags = append(tags, key)
	}

	weights := map[string]int{
		"field": 1,
		"usage": 99,
		"flag":  3,
		"env":   4,
	}

	weight := func(tags []string, i int) int {
		key := tags[i]
		w, ok := weights[key]
		if !ok {
			return 98
		}
		return w
	}

	sort.SliceStable(tags, func(i, j int) bool {
		iw := weight(tags, i)
		jw := weight(tags, j)

		if iw == jw {
			return tags[i] < tags[j]
		}

		return iw < jw
	})

	return tags
}
