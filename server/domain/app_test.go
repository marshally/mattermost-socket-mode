package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestNewApp_Valid(t *testing.T) {
	app, err := domain.NewApp(domain.AppConfig{
		AppID:         "myapp",
		DisplayName:   "My App",
		Enabled:       true,
		TargetUserID:  "user123",
		Secret:        []byte("secret"),
		AllowedRoutes: []string{"chat.answer"},
	})
	require.NoError(t, err)
	assert.Equal(t, "myapp", app.AppID())
	assert.Equal(t, "My App", app.DisplayName())
	assert.True(t, app.Enabled())
	assert.Equal(t, "user123", app.TargetUserID())
	assert.Equal(t, []string{"chat.answer"}, app.AllowedRoutes())
	assert.Equal(t, 300, app.SkewSeconds())
	assert.Equal(t, 300, app.ReplayWindowSeconds())
}

func TestNewApp_MissingAppID(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		TargetUserID: "user1", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_EmptySecret(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", TargetUserID: "user1", AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_MissingTargetUser(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestNewApp_NoRoutes(t *testing.T) {
	_, err := domain.NewApp(domain.AppConfig{
		AppID: "a", TargetUserID: "user1", Secret: []byte("s"),
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestApp_RotateSecret_RejectsEmpty(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.RotateSecret(nil), domain.ErrInvalidApp)
}

func TestApp_SetAllowedRoutes_RequiresOne(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.SetAllowedRoutes([]string{}), domain.ErrInvalidApp)
}

func TestApp_SetTargetUser_RejectsEmpty(t *testing.T) {
	app := mustNewApp(t)
	assert.ErrorIs(t, app.SetTargetUser(""), domain.ErrInvalidApp)
}

func TestApp_Data_RoundTrip(t *testing.T) {
	cfg := domain.AppConfig{
		AppID:               "app1",
		DisplayName:         "App One",
		Enabled:             true,
		TargetUserID:        "user1",
		Secret:              []byte("sec"),
		AllowedRoutes:       []string{"r"},
		AllowedTeamIDs:      []string{"team1"},
		AllowedChannelIDs:   []string{"channel1"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	}
	app, err := domain.NewApp(cfg)
	require.NoError(t, err)

	got := app.Data()
	assert.Equal(t, cfg.AppID, got.AppID)
	assert.Equal(t, cfg.DisplayName, got.DisplayName)
	assert.Equal(t, cfg.Enabled, got.Enabled)
	assert.Equal(t, cfg.TargetUserID, got.TargetUserID)
	assert.Equal(t, cfg.Secret, got.Secret)
	assert.Equal(t, cfg.AllowedRoutes, got.AllowedRoutes)
	assert.Equal(t, cfg.AllowedTeamIDs, got.AllowedTeamIDs)
	assert.Equal(t, cfg.AllowedChannelIDs, got.AllowedChannelIDs)
	assert.Equal(t, 60, got.SkewSeconds)
	assert.Equal(t, 120, got.ReplayWindowSeconds)

	roundTripped, err := domain.NewApp(got)
	require.NoError(t, err)
	assert.Equal(t, cfg.AppID, roundTripped.AppID())
	assert.Equal(t, cfg.DisplayName, roundTripped.DisplayName())
	assert.Equal(t, cfg.Enabled, roundTripped.Enabled())
	assert.Equal(t, cfg.TargetUserID, roundTripped.TargetUserID())
	assert.Equal(t, cfg.Secret, roundTripped.Data().Secret)
	assert.Equal(t, cfg.AllowedRoutes, roundTripped.AllowedRoutes())
	assert.Equal(t, cfg.AllowedTeamIDs, roundTripped.AllowedTeamIDs())
	assert.Equal(t, cfg.AllowedChannelIDs, roundTripped.AllowedChannelIDs())
	assert.Equal(t, 60, roundTripped.SkewSeconds())
	assert.Equal(t, 120, roundTripped.ReplayWindowSeconds())
}

func TestApp_DefensiveCopiesConstructorInput(t *testing.T) {
	cfg := domain.AppConfig{
		AppID:               "app",
		TargetUserID:        "target-user",
		Secret:              []byte("secret"),
		AllowedRoutes:       []string{"route"},
		AllowedTeamIDs:      []string{"team"},
		AllowedChannelIDs:   []string{"channel"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	}
	app, err := domain.NewApp(cfg)
	require.NoError(t, err)

	cfg.Secret[0] = 'X'
	cfg.AllowedRoutes[0] = "mutated-route"
	cfg.AllowedTeamIDs[0] = "mutated-team"
	cfg.AllowedChannelIDs[0] = "mutated-channel"

	data := app.Data()
	assert.Equal(t, []byte("secret"), data.Secret)
	assert.Equal(t, []string{"route"}, app.AllowedRoutes())
	assert.Equal(t, []string{"team"}, app.AllowedTeamIDs())
	assert.Equal(t, []string{"channel"}, app.AllowedChannelIDs())
}

func TestApp_DefensiveCopiesGetterOutput(t *testing.T) {
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               "app",
		TargetUserID:        "target-user",
		Secret:              []byte("secret"),
		AllowedRoutes:       []string{"route"},
		AllowedTeamIDs:      []string{"team"},
		AllowedChannelIDs:   []string{"channel"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	})
	require.NoError(t, err)

	routes := app.AllowedRoutes()
	teams := app.AllowedTeamIDs()
	channels := app.AllowedChannelIDs()
	routes[0] = "mutated-route"
	teams[0] = "mutated-team"
	channels[0] = "mutated-channel"

	assert.Equal(t, []string{"route"}, app.AllowedRoutes())
	assert.Equal(t, []string{"team"}, app.AllowedTeamIDs())
	assert.Equal(t, []string{"channel"}, app.AllowedChannelIDs())
}

func TestApp_DefensiveCopiesDataOutput(t *testing.T) {
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               "app",
		TargetUserID:        "target-user",
		Secret:              []byte("secret"),
		AllowedRoutes:       []string{"route"},
		AllowedTeamIDs:      []string{"team"},
		AllowedChannelIDs:   []string{"channel"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	})
	require.NoError(t, err)

	data := app.Data()
	data.Secret[0] = 'X'
	data.AllowedRoutes[0] = "mutated-route"
	data.AllowedTeamIDs[0] = "mutated-team"
	data.AllowedChannelIDs[0] = "mutated-channel"

	fresh := app.Data()
	assert.Equal(t, []byte("secret"), fresh.Secret)
	assert.Equal(t, []string{"route"}, fresh.AllowedRoutes)
	assert.Equal(t, []string{"team"}, fresh.AllowedTeamIDs)
	assert.Equal(t, []string{"channel"}, fresh.AllowedChannelIDs)
}

func TestApp_InvalidMutationsLeaveStateUnchanged(t *testing.T) {
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               "app",
		DisplayName:         "Original Name",
		Enabled:             true,
		TargetUserID:        "target-user",
		Secret:              []byte("secret"),
		AllowedRoutes:       []string{"route"},
		AllowedTeamIDs:      []string{"team"},
		AllowedChannelIDs:   []string{"channel"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	})
	require.NoError(t, err)

	before := app.Data()
	assert.ErrorIs(t, app.RotateSecret(nil), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.SetAllowedRoutes(nil), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.SetAllowedRoutes([]string{}), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.SetTargetUser(""), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.Rename(""), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.SetTiming(0, before.ReplayWindowSeconds), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())

	assert.ErrorIs(t, app.SetTiming(before.SkewSeconds, 0), domain.ErrInvalidApp)
	assert.Equal(t, before, app.Data())
}

func mustNewApp(t *testing.T) *domain.App {
	t.Helper()
	app, err := domain.NewApp(domain.AppConfig{
		AppID: "app", TargetUserID: "target-user", Secret: []byte("secret"), AllowedRoutes: []string{"route"},
	})
	require.NoError(t, err)
	return app
}
