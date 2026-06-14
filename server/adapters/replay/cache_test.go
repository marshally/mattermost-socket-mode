package replay

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestReplayCache_SeenAndMark(t *testing.T) {
	cache := NewReplayCache()
	defer cache.Stop()

	ctx := context.Background()

	seen, err := cache.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.False(t, seen)

	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(time.Minute)))

	seen, err = cache.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.True(t, seen)
}

func TestReplayCache_DifferentAppsSameEnvelope(t *testing.T) {
	cache := NewReplayCache()
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(time.Minute)))

	seen, err := cache.Seen(ctx, "app2", "env1")
	require.NoError(t, err)
	assert.False(t, seen)
}

func TestReplayCache_SweepRemovesExpired(t *testing.T) {
	cache := NewReplayCacheWithSweep(10 * time.Millisecond)
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(15*time.Millisecond)))

	key := replayKey{appID: "app1", envelopeID: "env1"}
	require.True(t, cache.has(key))

	require.Eventually(t, func() bool {
		return !cache.has(key)
	}, 250*time.Millisecond, 10*time.Millisecond)
}

func TestReplayCache_SeenRemovesExpiredEntryLazily(t *testing.T) {
	cache := NewReplayCache()
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(-time.Second)))

	seen, err := cache.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.False(t, seen)
}

func TestReplayCache_StopIsIdempotent(t *testing.T) {
	cache := NewReplayCacheWithSweep(10 * time.Millisecond)

	cache.Stop()
	cache.Stop()
}

func TestReplayCache_StopWaitsForSweepLoop(t *testing.T) {
	cache := &Cache{
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	stopped := make(chan struct{})

	go func() {
		cache.Stop()
		close(stopped)
	}()

	select {
	case <-cache.stop:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Stop did not signal the sweep loop to stop")
	}

	select {
	case <-stopped:
		t.Fatal("Stop returned before sweep loop exited")
	default:
	}

	close(cache.done)

	select {
	case <-stopped:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Stop did not return after sweep loop exited")
	}
}

func TestReplayCache_StopClosesDoneAfterSweepLoopExits(t *testing.T) {
	cache := NewReplayCacheWithSweep(10 * time.Millisecond)

	cache.Stop()

	select {
	case <-cache.done:
	default:
		t.Fatal("Stop returned before sweep loop exited")
	}
}

func TestReplayCache_NonPositiveSweepIntervalUsesDefault(t *testing.T) {
	ctx := context.Background()

	for _, interval := range []time.Duration{0, -time.Second} {
		cache := NewReplayCacheWithSweep(interval)

		require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(time.Minute)))
		seen, err := cache.Seen(ctx, "app1", "env1")
		require.NoError(t, err)
		assert.True(t, seen)

		cache.Stop()
	}
}

func TestReplayCache_ImplementsDomainReplayCache(t *testing.T) {
	var _ domain.ReplayCache = (*Cache)(nil)
}

func (c *Cache) has(key replayKey) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.entries[key]
	return ok
}
