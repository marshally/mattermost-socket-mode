package app_test

import (
	"context"
	"encoding/json"
	"errors"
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
	assertAppViewJSONShape(t, view)
}

func TestGetApp_NotFound(t *testing.T) {
	h := app.NewGetAppHandler(newMockRepo())

	_, err := h.Handle(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestGetApp_ReturnsRepositoryError(t *testing.T) {
	repo := newMockRepo()
	repo.getErr = errors.New("repository unavailable")
	h := app.NewGetAppHandler(repo)

	_, err := h.Handle(context.Background(), "app1")

	assert.ErrorIs(t, err, repo.getErr)
}

func assertAppViewJSONShape(t *testing.T, v interface{}) {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var fields map[string]interface{}
	require.NoError(t, json.Unmarshal(data, &fields))
	assert.Equal(t, map[string]interface{}{
		"app_id":                fields["app_id"],
		"display_name":          fields["display_name"],
		"enabled":               fields["enabled"],
		"target_user_id":        fields["target_user_id"],
		"allowed_routes":        fields["allowed_routes"],
		"allowed_team_ids":      fields["allowed_team_ids"],
		"allowed_channel_ids":   fields["allowed_channel_ids"],
		"skew_seconds":          fields["skew_seconds"],
		"replay_window_seconds": fields["replay_window_seconds"],
	}, fields)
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
