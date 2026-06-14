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
		AppID: "app1", TargetUserID: "user1", Secret: []byte("sec"), AllowedRoutes: []string{"r"},
		SkewSeconds: 60, ReplayWindowSeconds: 120,
	}
	app, err := domain.NewApp(cfg)
	require.NoError(t, err)
	got := app.Data()
	assert.Equal(t, cfg.AppID, got.AppID)
	assert.Equal(t, cfg.Secret, got.Secret)
	assert.Equal(t, cfg.AllowedRoutes, got.AllowedRoutes)
	assert.Equal(t, 60, got.SkewSeconds)
}

func mustNewApp(t *testing.T) *domain.App {
	t.Helper()
	app, err := domain.NewApp(domain.AppConfig{
		AppID: "app", TargetUserID: "target-user", Secret: []byte("secret"), AllowedRoutes: []string{"route"},
	})
	require.NoError(t, err)
	return app
}
