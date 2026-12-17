package xconfigvault

import (
	"context"
	"testing"
	"testing/synctest"
)

func TestRegisterCallbackStartsWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{config: &Config{Cache: DefaultCacheConfig()}, cache: newSecretCache(nil)}
		c.RegisterCallback(t.Context(), nil, func(SecretChangeEvent) {})
		if c.watcher == nil {
			t.Fatal("expected an active watcher")
		}
		c.StopWatching()
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		c.RegisterCallback(t.Context(), nil, func(SecretChangeEvent) {})
		if c.watcher != nil {
			t.Fatal("registered a watcher on a closed client")
		}
	})
}

func TestWatcherLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{config: &Config{Cache: &CacheConfig{}}, cache: newSecretCache(nil)}
		c.config.defaults()
		opts := &WatchOptions{}
		first, err := c.Watch(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if opts.RefreshInterval != 0 {
			t.Fatal("Watch modified caller options")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		second, err := c.Watch(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := <-first; ok {
			t.Fatal("previous watcher still active")
		}
		cancel()
		c.RegisterCallback(t.Context(), nil, func(SecretChangeEvent) {})
		if _, ok := <-second; ok {
			t.Fatal("canceled watcher still active")
		}
		if c.watcher == nil {
			t.Fatal("callback attached to canceled watcher")
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
