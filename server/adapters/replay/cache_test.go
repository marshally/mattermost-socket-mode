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

func TestReplayCache_ImplementsDomainReplayCache(t *testing.T) {
	var _ domain.ReplayCache = (*Cache)(nil)
}

func (c *Cache) has(key replayKey) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.entries[key]
	return ok
}
