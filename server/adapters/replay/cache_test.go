package replay_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/replay"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestReplayCache_SeenAndMark(t *testing.T) {
	cache := replay.NewReplayCache()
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
	cache := replay.NewReplayCache()
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(time.Minute)))

	seen, err := cache.Seen(ctx, "app2", "env1")
	require.NoError(t, err)
	assert.False(t, seen)
}

func TestReplayCache_SweepRemovesExpired(t *testing.T) {
	cache := replay.NewReplayCacheWithSweep(10 * time.Millisecond)
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(15*time.Millisecond)))

	require.Eventually(t, func() bool {
		seen, err := cache.Seen(ctx, "app1", "env1")
		require.NoError(t, err)
		return !seen
	}, 250*time.Millisecond, 10*time.Millisecond)
}

func TestReplayCache_SeenRemovesExpiredEntryLazily(t *testing.T) {
	cache := replay.NewReplayCache()
	defer cache.Stop()

	ctx := context.Background()
	require.NoError(t, cache.Mark(ctx, "app1", "env1", time.Now().Add(-time.Second)))

	seen, err := cache.Seen(ctx, "app1", "env1")
	require.NoError(t, err)
	assert.False(t, seen)
}

func TestReplayCache_StopIsIdempotent(t *testing.T) {
	cache := replay.NewReplayCacheWithSweep(10 * time.Millisecond)

	cache.Stop()
	cache.Stop()
}

func TestReplayCache_ImplementsDomainReplayCache(t *testing.T) {
	var _ domain.ReplayCache = (*replay.Cache)(nil)
}
