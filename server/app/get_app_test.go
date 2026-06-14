package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestGetApp_ReturnsView(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustDetailedApp("app1", []byte("sec"), []string{"r"}))
	h := app.NewGetAppHandler(repo)

	view, err := h.Handle(context.Background(), "app1")

	require.NoError(t, err)
	assert.Equal(t, "app1", view.AppID)
	assert.Equal(t, "Display app1", view.DisplayName)
	assert.True(t, view.Enabled)
	assert.Equal(t, "target-user", view.TargetUserID)
	assert.Equal(t, []string{"r"}, view.AllowedRoutes)
	assert.Equal(t, []string{"team1", "team2"}, view.AllowedTeamIDs)
	assert.Equal(t, []string{"channel1", "channel2"}, view.AllowedChannelIDs)
	assert.Equal(t, 120, view.SkewSeconds)
	assert.Equal(t, 240, view.ReplayWindowSeconds)
	assertNoSecretFields(t, view)
}

func TestGetApp_NotFound(t *testing.T) {
	h := app.NewGetAppHandler(newMockRepo())

	_, err := h.Handle(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func assertNoSecretFields(t *testing.T, v interface{}) {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var fields map[string]interface{}
	require.NoError(t, json.Unmarshal(data, &fields))
	assert.NotContains(t, fields, "secret")
	assert.NotContains(t, fields, "Secret")
	assert.NotContains(t, fields, "sig")
	assert.NotContains(t, fields, "signature")
}

func mustDetailedApp(appID string, secret []byte, routes []string) *domain.App {
	a, err := domain.NewApp(domain.AppConfig{
		AppID:               appID,
		DisplayName:         "Display " + appID,
		Enabled:             true,
		TargetUserID:        "target-user",
		Secret:              secret,
		AllowedRoutes:       routes,
		AllowedTeamIDs:      []string{"team1", "team2"},
		AllowedChannelIDs:   []string{"channel1", "channel2"},
		SkewSeconds:         120,
		ReplayWindowSeconds: 240,
	})
	if err != nil {
		panic(err)
	}
	return a
}
