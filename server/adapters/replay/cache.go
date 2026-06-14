package replay

import (
	"context"
	"sync"
	"time"
)

const defaultSweepInterval = 60 * time.Second

type replayKey struct {
	appID      string
	envelopeID string
}

type Cache struct {
	mu      sync.Mutex
	entries map[replayKey]time.Time
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func NewReplayCache() *Cache {
	return NewReplayCacheWithSweep(defaultSweepInterval)
}

func NewReplayCacheWithSweep(interval time.Duration) *Cache {
	if interval <= 0 {
		interval = defaultSweepInterval
	}
	cache := &Cache{
		entries: make(map[replayKey]time.Time),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go cache.sweepLoop(interval)
	return cache
}

func (c *Cache) Seen(_ context.Context, appID, envelopeID string) (bool, error) {
	key := replayKey{appID: appID, envelopeID: envelopeID}

	c.mu.Lock()
	defer c.mu.Unlock()

	expiry, ok := c.entries[key]
	if !ok {
		return false, nil
	}
	if !expiry.After(time.Now()) {
		delete(c.entries, key)
		return false, nil
	}
	return true, nil
}

func (c *Cache) Mark(_ context.Context, appID, envelopeID string, expiry time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[replayKey{appID: appID, envelopeID: envelopeID}] = expiry
	return nil
}

func (c *Cache) Stop() {
	c.once.Do(func() {
		close(c.stop)
	})
	<-c.done
}

func (c *Cache) Stopped() <-chan struct{} {
	return c.done
}

func (c *Cache) sweepLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(c.done)

	for {
		select {
		case <-ticker.C:
			c.sweep(time.Now())
		case <-c.stop:
			return
		}
	}
}

func (c *Cache) sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, expiry := range c.entries {
		if !expiry.After(now) {
			delete(c.entries, key)
		}
	}
}
