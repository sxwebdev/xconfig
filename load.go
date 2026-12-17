package xconfig

import (
	"slices"

	"github.com/sxwebdev/xconfig/plugins"
	"github.com/sxwebdev/xconfig/plugins/customdefaults"
	"github.com/sxwebdev/xconfig/plugins/defaults"
	"github.com/sxwebdev/xconfig/plugins/env"
	"github.com/sxwebdev/xconfig/plugins/flag"
	"github.com/sxwebdev/xconfig/plugins/loader"
)

// Load creates a xconfig manager with defaults, environment variables,
// and flags (in that order) and optionally file loaders based on the provided
// Files map and parses them right away.
func Load(conf any, opts ...Option) (Config, error) {
	return load(conf, opts...)
}

func load(conf any, opts ...Option) (*config, error) {
	return loadConfig(conf, true, opts...)
}

func loadForDocumentation(conf any, opts ...Option) (*config, error) {
	return loadConfig(conf, false, opts...)
}

func loadConfig(conf any, publishSnapshot bool, opts ...Option) (*config, error) {
	o := &options{
		loader: &loader.Loader{},
	}
	for _, opt := range opts {
		opt(o)
	}

	for _, p := range o.plugins {
		if a, ok := p.(plugins.SecretProvider); ok {
			o.protect = true
			o.protectAll = o.protectAll || a.ProtectAllFields()
			if publishSnapshot {
				a.SetEnvPrefix(o.envPrefix)
			}
		}
	}
	if o.protectAll {
		o.skipFiles = true
		o.skipEnv = true
		o.skipFlags = true
		o.skipCustomDefaults = true
		o.skipDefaults = true
	}
	if !publishSnapshot {
		// Documentation must not unlock an external provider.
		o.plugins = slices.DeleteFunc(slices.Clone(o.plugins), func(p plugins.Plugin) bool {
			_, sensitive := p.(plugins.SecretProvider)
			_, external := p.(interface{ SkipDocumentation() })
			return o.offline || external || sensitive || o.protectAll
		})
		if o.offline {
			o.skipFiles = true
			o.skipEnv = true
			o.skipFlags = true
			o.skipCustomDefaults = true
			o.protect = true
		}
	}
	// Apply disallow unknown fields to loader if set
	if o.loader != nil && o.disallowUnknownFields {
		o.loader.DisallowUnknownFields(true)
	}

	var watch *fileWatch
	if o.watchFiles && !o.skipFiles && o.loader != nil {
		var err error
		if watch, err = newFileWatch(conf, o); err != nil {
			return &config{target: conf, options: o}, err
		}
	}

	var filePlugins []plugins.Plugin
	switch {
	case watch != nil:
		filePlugins, _ = watch.applied.Plugins()
	case !o.skipFiles:
		filePlugins = o.loader.Plugins()
	}

	ps := o.chain(filePlugins)
	c, err := newConfig(conf, ps...)
	if err != nil {
		return c, err
	}

	c.options = o
	c.watch = watch

	err = c.parse(publishSnapshot)
	if watch != nil {
		c.acceptUnknownFields()
	}
	if err != nil {
		return c, err
	}

	return c, nil
}

// chain returns the plugins Load parses, lowest priority first, with files as
// the config file plugins.
func (o *options) chain(files []plugins.Plugin) []plugins.Plugin {
	ps := make([]plugins.Plugin, 0)

	// Register default metadata early for usage/documentation
	if !o.skipDefaults {
		ps = append(ps, defaults.NewMetaOnly())
	}

	if !o.skipCustomDefaults {
		ps = append(ps, customdefaults.New())
	}

	ps = append(ps, files...)

	if o.protect {
		for i, p := range ps {
			if w, ok := p.(plugins.Walker); ok {
				ps[i] = &guardedSource{source: w}
			}
		}
	}
	// Apply defaults after loading files to fill in zero values including those in loaded maps
	// Use NewWithRescan to rescan the structure and find fields in maps that were created during loading
	if !o.skipDefaults {
		ps = append(ps, defaults.NewWithRescan(o.loader))
	}

	if !o.skipEnv {
		ps = append(ps, env.New(o.envPrefix))
	}

	if !o.skipFlags {
		ps = append(ps, flag.Standard())
	}

	if o.protect {
		for _, p := range ps {
			if safe, ok := p.(interface{ ProtectSecrets() }); ok {
				safe.ProtectSecrets()
			}
		}
	}
	if len(o.plugins) > 0 {
		ps = append(ps, o.plugins...)
	}

	return ps
}
