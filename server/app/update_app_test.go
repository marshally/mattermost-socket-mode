package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestUpdateApp_Valid(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("oldsec"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)
	err := h.Handle(context.Background(), app.UpdateAppCommand{
		AppID:         "app1",
		DisplayName:   "Updated",
		Enabled:       true,
		TargetUserID:  "newuser",
		AllowedRoutes: []string{"r", "s"},
	})
	require.NoError(t, err)
	a, _ := repo.Get(context.Background(), "app1")
	assert.Equal(t, "Updated", a.DisplayName())
	assert.Equal(t, "newuser", a.TargetUserID())
}

func TestUpdateApp_NotFound(t *testing.T) {
	h := app.NewUpdateAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.UpdateAppCommand{AppID: "missing"})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestUpdateApp_SavesMutatedApp(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("oldsec"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)

	err := h.Handle(context.Background(), app.UpdateAppCommand{
		AppID:        "app1",
		DisplayName:  "Saved",
		TargetUserID: "saved-user",
	})

	require.NoError(t, err)
	a, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, "Saved", a.DisplayName())
	assert.Equal(t, "saved-user", a.TargetUserID())
}

func TestUpdateApp_RotatesSecretOnlyWhenProvided(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	_ = repo.Save(ctx, mustApp("app1", []byte("oldsec"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)

	require.NoError(t, h.Handle(ctx, app.UpdateAppCommand{AppID: "app1"}))
	a, err := repo.Get(ctx, "app1")
	require.NoError(t, err)
	assert.Equal(t, []byte("oldsec"), a.Data().Secret)

	require.NoError(t, h.Handle(ctx, app.UpdateAppCommand{
		AppID:  "app1",
		Secret: []byte("newsec"),
	}))
	a, err = repo.Get(ctx, "app1")
	require.NoError(t, err)
	assert.Equal(t, []byte("newsec"), a.Data().Secret)
}

func TestUpdateApp_AppliesAllowlistsAndTiming(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	_ = repo.Save(ctx, mustApp("app1", []byte("s"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)

	err := h.Handle(ctx, app.UpdateAppCommand{
		AppID:               "app1",
		AllowedRoutes:       []string{"r", "s"},
		AllowedTeamIDs:      []string{"team1"},
		AllowedChannelIDs:   []string{"chan1", "chan2"},
		SkewSeconds:         30,
		ReplayWindowSeconds: 60,
	})

	require.NoError(t, err)
	a, err := repo.Get(ctx, "app1")
	require.NoError(t, err)
	assert.Equal(t, []string{"r", "s"}, a.AllowedRoutes())
	assert.Equal(t, []string{"team1"}, a.AllowedTeamIDs())
	assert.Equal(t, []string{"chan1", "chan2"}, a.AllowedChannelIDs())
	assert.Equal(t, 30, a.SkewSeconds())
	assert.Equal(t, 60, a.ReplayWindowSeconds())
}

func TestUpdateApp_PreservesZeroTimingSide(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	_ = repo.Save(ctx, mustApp("app1", []byte("s"), []string{"r"}))
	h := app.NewUpdateAppHandler(repo)

	err := h.Handle(ctx, app.UpdateAppCommand{
		AppID:       "app1",
		SkewSeconds: 45,
	})

	require.NoError(t, err)
	a, err := repo.Get(ctx, "app1")
	require.NoError(t, err)
	assert.Equal(t, 45, a.SkewSeconds())
	assert.Equal(t, 300, a.ReplayWindowSeconds())
}
