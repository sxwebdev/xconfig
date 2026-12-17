// Package xconfig provides a lightweight, zero-dependency, and highly extensible
// configuration management library for Go applications.
//
// # Overview
//
// xconfig enables you to build type-safe configuration for your applications using
// a plugin-based architecture. Mix and match only the configuration sources you need:
// defaults, environment variables, command-line flags, configuration files, secret
// providers, and more. Plugins implementing [plugins.Refreshable] support background
// config refresh for real-time updates without restart.
//
// # Quick Start
//
// Define your configuration as a struct with tags:
//
//	type Config struct {
//	    Host     string `default:"localhost" env:"HOST" flag:"host" usage:"Server host"`
//	    Port     int    `default:"8080" env:"PORT" flag:"port" usage:"Server port"`
//	    Debug    bool   `default:"false" env:"DEBUG" flag:"debug" usage:"Debug mode"`
//	    Database struct {
//	        Host     string `default:"localhost" env:"DB_HOST" usage:"Database host"`
//	        Port     int    `default:"5432" env:"DB_PORT" usage:"Database port"`
//	        Password string `vault:"true" env:"DB_PASSWORD" secret:"true" usage:"Database password"`
//	    }
//	}
//
// Load configuration from multiple sources:
//
//	cfg := &Config{}
//	_, err := xconfig.Load(cfg)
//	if err != nil {
//	    log.Fatal(err)
//	}
//
// The Load function automatically processes configuration in this order:
//  1. Default values from struct tags
//  2. Custom defaults via SetDefaults() method
//  3. Configuration files (if provided)
//  4. Environment variables
//  5. Command-line flags
//  6. Custom plugins (vault, etc.) — highest priority
//
// # Configuration Sources
//
// ## Default Values
//
// Use the "default" tag to specify default values:
//
//	type Config struct {
//	    Port    int    `default:"8080"`
//	    Timeout int    `default:"30"`
//	    Enabled bool   `default:"true"`
//	}
//
// ## Environment Variables
//
// Use the "env" tag to bind fields to environment variables:
//
//	type Config struct {
//	    APIKey string `env:"API_KEY"`
//	    Secret string `env:"SECRET"`
//	}
//
// Add a prefix to all environment variables:
//
//	_, err := xconfig.Load(cfg, xconfig.WithEnvPrefix("MYAPP"))
//	// Will look for: MYAPP_API_KEY, MYAPP_SECRET
//
// The env plugin can also populate slices of structs and maps directly from
// environment variables — including nil/empty containers. Slices grow
// automatically to fit the largest index found; map entries take the suffix
// after the map's env prefix as their key (case preserved).
//
//	type Item struct {
//	    Key1 string
//	    Key2 string
//	}
//
//	type Config struct {
//	    Items   []Item                   // ITEMS_0_KEY_1=..., ITEMS_1_KEY_1=...
//	    Tags    map[string]string        // TAGS_FOO=v1, TAGS_BAR=v2
//	    Servers map[string]Item          // SERVERS_PRIMARY_KEY_1=..., SERVERS_BACKUP_KEY_2=...
//	}
//
// Pointer element types ([]*T, map[string]*T) are also supported — empty
// slots are allocated as &T{}.
//
// An env tag on a field nested inside a slice element or map value acts as a
// per-segment override (the surrounding slice index or map key is preserved
// so different elements don't collide on the same env var). At the top level
// the env tag still anchors the full env name as before.
//
// ## Command-Line Flags
//
// Use the "flag" tag to bind fields to command-line flags:
//
//	type Config struct {
//	    Host string `flag:"host" usage:"Server hostname"`
//	    Port int    `flag:"port" usage:"Server port"`
//	}
//
// ## Configuration Files
//
// Load configuration from JSON, YAML, TOML, or any other format:
//
//	import (
//	    "github.com/sxwebdev/xconfig/decoders/xconfigjson"
//	    "github.com/sxwebdev/xconfig/decoders/xconfigyaml"
//	    "github.com/sxwebdev/xconfig/plugins/loader"
//	)
//
//	l, err := loader.NewLoader(map[string]loader.Unmarshal{
//	    "json": xconfigjson.New().Unmarshal,
//	    "yaml": xconfigyaml.New().Unmarshal,
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	err = l.AddFile("config.json", false)
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	_, err = xconfig.Load(cfg, xconfig.WithLoader(l))
//
// ## Custom Defaults
//
// Implement SetDefaults() for programmatic default values:
//
//	type Config struct {
//	    URLs []string
//	    Port int
//	}
//
//	func (c *Config) SetDefaults() {
//	    c.URLs = []string{"https://api.example.com"}
//	    c.Port = 8080
//	}
//
// # Encrypted local profiles
//
// The optional github.com/sxwebdev/xconfig/sourcers/xconfiglocal module reads
// fields tagged secret:"true" in a trusted process started by xconfig run.
// Initialize a profile with xconfig init and enter values with xconfig set.
// A service can use the same fields with the Vault plugin in production.
//
//	client, err := xconfiglocal.NewFromSession()
//	if err != nil {
//	    return err
//	}
//	defer client.Close()
//	xc, err := xconfig.Load(&Config{}, xconfig.WithPlugins(client.Plugin(ctx)))
//
// Keep the client open throughout refresh. Use [WithOfflineDocumentation]
// with a fresh struct to document the schema without opening external providers.
//
// # HashiCorp Vault Integration
//
// Use the vault plugin to load secrets from HashiCorp Vault with automatic token renewal,
// batch loading, auto-retry, and background refresh:
//
//	import "github.com/sxwebdev/xconfig/sourcers/xconfigvault"
//
//	type Config struct {
//	    DBPassword string `vault:"true" env:"DB_PASSWORD" secret:"true"`
//	    APIKey     string `vault:"true" env:"API_KEY" secret:"true"`
//	}
//
//	vaultClient, err := xconfigvault.New(ctx, &xconfigvault.Config{
//	    Address:    os.Getenv("VAULT_ADDR"),
//	    Auth:       xconfigvault.WithKubernetes("my-service-role"),
//	    SecretPath: "kv/myservice/config",
//	})
//	if err != nil {
//	    return err
//	}
//	defer vaultClient.Close()
//
//	cfg := &Config{}
//	xc, err := xconfig.Load(cfg, xconfig.WithPlugins(vaultClient.Plugin(ctx)))
//
// Use vault:"true" to mark fields sourced from Vault. Register the provider
// after public sources and before validation. Usage and Markdown omit values
// for fields tagged with vault:"true" or secret.
//
// # Background Config Refresh
//
// Plugins implementing [plugins.Refreshable] support background updates without
// mutating the struct originally passed to Load. Publish owned snapshots to readers:
//
//	results, err := xc.StartRefresh(ctx, time.Minute)
//	if err != nil {
//	    return err
//	}
//	defer xc.StopRefresh()
//	go func() {
//	    for result := range results {
//	        if result.Err != nil {
//	            log.Printf("config refresh failed: %v", result.Err)
//	        }
//	        for _, warning := range result.Warnings {
//	            log.Printf("config refresh warning: %v", warning)
//	        }
//	        if !result.Published {
//	            continue
//	        }
//	        latest, err := xconfig.Snapshot[Config](xc)
//	        if err != nil {
//	            continue
//	        }
//	        active.Store(&latest)
//	    }
//	}()
//
// FieldChange.FieldName contains the full field path. Events intentionally omit old
// and new values so secret material cannot leak through logs or metrics.
//
// # Secret Management
//
// Use the secret tag to mark fields as sensitive. The secret plugin can also load
// values from a custom provider:
//
//	import "github.com/sxwebdev/xconfig/plugins/secret"
//
//	type Config struct {
//	    DBPassword string `secret:"DATABASE_PASSWORD"`
//	    APIToken   string `secret:"API_TOKEN"`
//	}
//
//	secretProvider := func(name string) (string, error) {
//	    return fetchFromVault(name)
//	}
//
//	_, err := xconfig.Load(cfg, xconfig.WithPlugins(secret.New(secretProvider)))
//
// # Validation
//
// Add validation by implementing the Validate() method:
//
//	type Config struct {
//	    Port int `default:"8080"`
//	}
//
//	func (c *Config) Validate() error {
//	    if c.Port < 1 || c.Port > 65535 {
//	        return fmt.Errorf("invalid port: %d", c.Port)
//	    }
//	    return nil
//	}
//
// Or use external validators with the validate plugin:
//
//	import (
//	    "github.com/go-playground/validator/v10"
//	    "github.com/sxwebdev/xconfig/plugins/validate"
//	)
//
//	type Config struct {
//	    Email string `validate:"required,email"`
//	    Age   int    `validate:"gte=0,lte=130"`
//	}
//
//	v := validator.New()
//	_, err := xconfig.Load(cfg, xconfig.WithPlugins(
//	    validate.New(func(a any) error {
//	        return v.Struct(a)
//	    }),
//	))
//
// # Available Tags
//
// The following struct tags are supported:
//
//   - default: Default value for the field
//   - env: Environment variable name
//   - flag: Command-line flag name
//   - secret: Select a private leaf or a literal key for local profiles
//   - vault: Field sourced from HashiCorp Vault (vault:"true")
//   - usage: Description for documentation and help text
//   - xconfig: Override field name in flat structure
//
// # Supported Types
//
// xconfig supports all basic Go types, time.Duration, slices of basic types,
// and any type implementing encoding.TextUnmarshaler:
//
//   - string, bool
//   - int, int8, int16, int32, int64
//   - uint, uint8, uint16, uint32, uint64
//   - float32, float64
//   - time.Duration
//   - []string, []int, []float64, etc.
//   - Custom types via encoding.TextUnmarshaler
//
// # Custom Plugins
//
// Create custom plugins by implementing the Plugin interface with either
// Walker or Visitor. For background refresh support, also implement Refreshable:
//
//	import (
//	    "github.com/sxwebdev/xconfig/flat"
//	    "github.com/sxwebdev/xconfig/plugins"
//	)
//
//	type myPlugin struct {
//	    fields flat.Fields
//	}
//
//	func (p *myPlugin) Visit(fields flat.Fields) error {
//	    p.fields = fields
//	    return nil
//	}
//
//	func (p *myPlugin) Parse() error {
//	    // Load configuration for each field
//	    return nil
//	}
//
//	// Optional: implement Refreshable for background updates. target is an
//	// isolated working copy; report changes made during this call.
//	func (p *myPlugin) Refresh(ctx context.Context, target any) (plugins.RefreshOutcome, error) {
//	    cfg := target.(*Config)
//	    // Re-fetch and update cfg.
//	    return plugins.RefreshOutcome{}, nil
//	}
//
//	// Use your plugin
//	_, err := xconfig.Custom(cfg, &myPlugin{})
//
// # Documentation Generation
//
// Generate markdown documentation for your configuration:
//
//	markdown, err := xconfig.GenerateMarkdown(cfg)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	os.WriteFile("CONFIG.md", []byte(markdown), 0644)
//
// # Options
//
// Control which plugins are enabled:
//
//	_, err := xconfig.Load(cfg,
//	    xconfig.WithSkipDefaults(),      // Skip 'default' tags
//	    xconfig.WithSkipEnv(),            // Skip environment variables
//	    xconfig.WithSkipFlags(),          // Skip command-line flags
//	    xconfig.WithEnvPrefix("MYAPP"),   // Add prefix to env vars
//	    xconfig.WithPlugins(myPlugin),    // Add custom plugins
//	)
//
// For more information and examples, see:
// https://github.com/sxwebdev/xconfig
package xconfig
