package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
)

func TestListApps_OmitsSecret(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("a1", []byte("s1"), []string{"r"}))
	_ = repo.Save(context.Background(), mustApp("a2", []byte("s2"), []string{"r"}))
	h := app.NewListAppsHandler(repo)

	views, err := h.Handle(context.Background())

	require.NoError(t, err)
	assert.Len(t, views, 2)
	for _, v := range views {
		assertAppViewJSONShape(t, v)
	}
}

func TestListApps_ReturnsAllViews(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustDetailedApp("a1", []byte("s1"), []string{"r1"}))
	_ = repo.Save(context.Background(), mustDetailedApp("a2", []byte("s2"), []string{"r2"}))
	h := app.NewListAppsHandler(repo)

	views, err := h.Handle(context.Background())

	require.NoError(t, err)
	require.Len(t, views, 2)
	byID := map[string]*app.AppView{}
	for _, view := range views {
		byID[view.AppID] = view
	}
	require.Contains(t, byID, "a1")
	require.Contains(t, byID, "a2")
	assert.Equal(t, "Display a1", byID["a1"].DisplayName)
	assert.Equal(t, []string{"r1"}, byID["a1"].AllowedRoutes)
	assert.Equal(t, "Display a2", byID["a2"].DisplayName)
	assert.Equal(t, []string{"r2"}, byID["a2"].AllowedRoutes)
	for _, view := range views {
		assertAppViewJSONShape(t, view)
	}
}

func TestListApps_ReturnsRepositoryError(t *testing.T) {
	repo := newMockRepo()
	repo.listErr = errors.New("repository unavailable")
	h := app.NewListAppsHandler(repo)

	_, err := h.Handle(context.Background())

	assert.ErrorIs(t, err, repo.listErr)
}
