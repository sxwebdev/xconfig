package xconfigvault

import (
	"context"
	"slices"
	"sync"
	"time"
)

// SecretChangeEvent is emitted when a secret value changes.
type SecretChangeEvent struct {
	Path string
	Key  string
	Time time.Time
}

// WatchOptions configures secret watching.
type WatchOptions struct {
	// Paths to watch for changes (format: "mount/path#key" or "path#key")
	Paths []string

	// RefreshInterval overrides the default refresh interval from cache config.
	RefreshInterval time.Duration

	// OnChange callback when any watched secret changes.
	// Runs synchronously. Call Close or StopWatching from a separate goroutine.
	OnChange func(event SecretChangeEvent)
}

// secretWatcher watches secrets for changes.
type secretWatcher struct {
	client  *Client
	options WatchOptions
	changes chan SecretChangeEvent
	done    <-chan struct{}
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	// client.mu protects callbacks and options.Paths.
	callbacks []func(SecretChangeEvent)
}

// Watch starts watching secrets for changes. A new Watch replaces the previous
// watcher. Its channel closes on cancellation, replacement or client shutdown.
func (c *Client) Watch(ctx context.Context, opts *WatchOptions) (<-chan SecretChangeEvent, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, ErrClientClosed
	}
	if c.watcher != nil {
		c.watcher.cancel()
	}
	var options WatchOptions
	if opts != nil {
		options = *opts
		options.Paths = slices.Clone(opts.Paths)
	}
	return c.startWatcherLocked(ctx, options).changes, nil
}

func (c *Client) startWatcherLocked(ctx context.Context, opts WatchOptions) *secretWatcher {
	if opts.RefreshInterval <= 0 {
		opts.RefreshInterval = c.config.Cache.RefreshInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &secretWatcher{
		client:  c,
		options: opts,
		changes: make(chan SecretChangeEvent, 100),
		done:    ctx.Done(),
		cancel:  cancel,
	}
	c.watcher = w
	w.wg.Go(func() {
		defer cancel()
		w.run(ctx)
		c.mu.Lock()
		if c.watcher == w {
			c.watcher = nil
		}
		close(w.changes)
		c.mu.Unlock()
	})
	return w
}

// RegisterCallback registers a callback for secret changes on specific paths.
// The provided context is used when starting the watcher (if not already running).
// Callbacks run synchronously. Use a separate goroutine to call Close or StopWatching.
func (c *Client) RegisterCallback(ctx context.Context, paths []string, callback func(SecretChangeEvent)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || callback == nil {
		return
	}
	w := c.watcher
	if w != nil {
		// Cancellation can precede the worker clearing c.watcher.
		select {
		case <-w.done:
			w = nil
		default:
		}
	}
	if w == nil {
		w = c.startWatcherLocked(ctx, WatchOptions{})
	}
	w.callbacks = append(w.callbacks, callback)
	for _, path := range paths {
		if !slices.Contains(w.options.Paths, path) {
			w.options.Paths = append(w.options.Paths, path)
		}
	}
}

// StopWatching cancels the current watcher and waits for it to finish.
func (c *Client) StopWatching() {
	c.mu.Lock()
	w := c.watcher
	c.watcher = nil
	c.mu.Unlock()
	if w != nil {
		w.stop()
	}
}

func (w *secretWatcher) run(ctx context.Context) {
	ticker := time.NewTicker(w.options.RefreshInterval)
	defer ticker.Stop()

	w.client.mu.RLock()
	paths := slices.Clone(w.options.Paths)
	w.client.mu.RUnlock()
	values := make(map[string]string)
	for _, path := range paths {
		if ctx.Err() != nil {
			return
		}
		value, err := w.client.Get(ctx, path)
		if err == nil {
			values[path] = value
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.checkForChanges(ctx, values)
		}
	}
}

// checkForChanges checks all watched paths for changes.
func (w *secretWatcher) checkForChanges(ctx context.Context, values map[string]string) {
	w.client.mu.RLock()
	paths := slices.Clone(w.options.Paths)
	callbacks := slices.Clone(w.callbacks)
	w.client.mu.RUnlock()

	for _, path := range paths {
		if ctx.Err() != nil {
			return
		}
		// Invalidate cache to get fresh value
		w.client.InvalidateCache(path)

		newValue, err := w.client.Get(ctx, path)
		if err != nil {
			continue
		}

		oldValue, exists := values[path]
		if !exists {
			values[path] = newValue
			continue
		}

		if newValue != oldValue {
			// Parse path to get key
			_, key, _ := parsePath(path)

			event := SecretChangeEvent{
				Path: path,
				Key:  key,
				Time: time.Now(),
			}

			// Update stored value
			values[path] = newValue

			// Send to channel (non-blocking)
			select {
			case w.changes <- event:
			default:
				// Channel full, skip
			}

			// Call OnChange callback
			if w.options.OnChange != nil {
				w.options.OnChange(event)
			}

			// Call registered callbacks
			for _, cb := range callbacks {
				cb(event)
			}
		}
	}
}

func (w *secretWatcher) stop() {
	w.cancel()
	w.wg.Wait()
}
