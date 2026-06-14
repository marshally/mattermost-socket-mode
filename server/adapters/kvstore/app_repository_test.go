package kvstore_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost-server/v6/model"
	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/kvstore"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestAppRepository_SaveAndGet(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustStoredAppJSON(t, app)

	api.On("KVSet", "app_app1", mock.Anything).Run(func(args mock.Arguments) {
		raw := args.Get(1).([]byte)
		var stored map[string]any
		require.NoError(t, json.Unmarshal(raw, &stored))
		assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("secret-app1")), stored["secret_b64"])
		assert.NotContains(t, stored, "secret")
	}).Return(nil).Once()
	api.On("KVGet", "app_app1").Return(appBytes, nil).Once()

	repo := kvstore.NewAppRepository(api)
	require.NoError(t, repo.Save(context.Background(), app))

	got, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, app.Data(), got.Data())
	api.AssertExpectations(t)
	api.AssertNotCalled(t, "KVGet", "_apps_index_")
	api.AssertNotCalled(t, "KVSet", "_apps_index_", mock.Anything)
}

func TestAppRepository_Save_PropagatesKVSetFailure(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appErr := model.NewAppError("test", "kv_set_failed", nil, "", 500)

	api.On("KVSet", "app_app1", mock.Anything).Return(appErr).Once()

	repo := kvstore.NewAppRepository(api)
	err := repo.Save(context.Background(), app)

	require.Error(t, err)
	assert.Same(t, appErr, err)
	api.AssertExpectations(t)
	api.AssertNotCalled(t, "KVGet", "_apps_index_")
	api.AssertNotCalled(t, "KVSet", "_apps_index_", mock.Anything)
}

func TestAppRepository_Get_NotFound(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_missing").Return(nil, nil).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.Get(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Delete(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustStoredAppJSON(t, app)

	api.On("KVGet", "app_app1").Return(appBytes, nil).Once()
	api.On("KVDelete", "app_app1").Return(nil).Once()

	repo := kvstore.NewAppRepository(api)
	require.NoError(t, repo.Delete(context.Background(), "app1"))
	api.AssertExpectations(t)
	api.AssertNotCalled(t, "KVGet", "_apps_index_")
	api.AssertNotCalled(t, "KVSet", "_apps_index_", mock.Anything)
}

func TestAppRepository_DeleteMissing_ReturnsNotFound(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_missing").Return(nil, nil).Once()

	repo := kvstore.NewAppRepository(api)
	err := repo.Delete(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
	api.AssertNotCalled(t, "KVDelete", "app_missing")
}

func TestAppRepository_Delete_PropagatesKVDeleteFailure(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustStoredAppJSON(t, app)
	appErr := model.NewAppError("test", "kv_delete_failed", nil, "", 500)

	api.On("KVGet", "app_app1").Return(appBytes, nil).Once()
	api.On("KVDelete", "app_app1").Return(appErr).Once()

	repo := kvstore.NewAppRepository(api)
	err := repo.Delete(context.Background(), "app1")

	require.Error(t, err)
	assert.Same(t, appErr, err)
	api.AssertExpectations(t)
	api.AssertNotCalled(t, "KVGet", "_apps_index_")
	api.AssertNotCalled(t, "KVSet", "_apps_index_", mock.Anything)
}

func TestAppRepository_List_UsesKVListFiltersAndPaginates(t *testing.T) {
	api := &plugintest.API{}
	app1 := mustApp(t, "app1")
	app2 := mustApp(t, "app2")

	api.On("KVList", 0, mock.AnythingOfType("int")).Return([]string{"app_app1", "config", "_apps_index_"}, nil).Once()
	api.On("KVList", 1, mock.AnythingOfType("int")).Return([]string{"app_app2"}, nil).Once()
	api.On("KVList", 2, mock.AnythingOfType("int")).Return([]string{}, nil).Once()
	api.On("KVGet", "app_app1").Return(mustStoredAppJSON(t, app1), nil).Once()
	api.On("KVGet", "app_app2").Return(mustStoredAppJSON(t, app2), nil).Once()

	repo := kvstore.NewAppRepository(api)
	got, err := repo.List(context.Background())

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, app1.Data(), got[0].Data())
	assert.Equal(t, app2.Data(), got[1].Data())
	api.AssertExpectations(t)
}

func TestAppRepository_List_PropagatesKVListFailure(t *testing.T) {
	api := &plugintest.API{}
	appErr := model.NewAppError("test", "kv_list_failed", nil, "", 500)

	api.On("KVList", 0, mock.AnythingOfType("int")).Return(nil, appErr).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.List(context.Background())

	require.Error(t, err)
	assert.Same(t, appErr, err)
	api.AssertExpectations(t)
}

func TestAppRepository_List_ReturnsErrorForMissingListedAppKey(t *testing.T) {
	api := &plugintest.API{}

	api.On("KVList", 0, mock.AnythingOfType("int")).Return([]string{"app_missing"}, nil).Once()
	api.On("KVGet", "app_missing").Return(nil, nil).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.List(context.Background())

	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_List_ReturnsErrorForCorruptListedApp(t *testing.T) {
	api := &plugintest.API{}

	api.On("KVList", 0, mock.AnythingOfType("int")).Return([]string{"app_app1"}, nil).Once()
	api.On("KVGet", "app_app1").Return([]byte(`{"app_id":`), nil).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.List(context.Background())

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Get_CorruptStoredSecretReturnsError(t *testing.T) {
	api := &plugintest.API{}
	raw := []byte(`{"app_id":"app1","target_user_id":"uid","secret_b64":"not base64!","allowed_routes":["r"]}`)
	api.On("KVGet", "app_app1").Return(raw, nil).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.Get(context.Background(), "app1")

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Get_CorruptJSONReturnsError(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_app1").Return([]byte(`{"app_id":`), nil).Once()

	repo := kvstore.NewAppRepository(api)
	_, err := repo.Get(context.Background(), "app1")

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func mustApp(t *testing.T, appID string) *domain.App {
	t.Helper()
	app, err := domain.NewApp(domain.AppConfig{
		AppID:               appID,
		DisplayName:         "Test " + appID,
		Enabled:             true,
		TargetUserID:        "uid",
		Secret:              []byte("secret-" + appID),
		AllowedRoutes:       []string{"route"},
		AllowedTeamIDs:      []string{"team"},
		AllowedChannelIDs:   []string{"channel"},
		SkewSeconds:         60,
		ReplayWindowSeconds: 120,
	})
	require.NoError(t, err)
	return app
}

func mustStoredAppJSON(t *testing.T, app *domain.App) []byte {
	t.Helper()
	d := app.Data()
	raw, err := json.Marshal(map[string]any{
		"app_id":                d.AppID,
		"display_name":          d.DisplayName,
		"enabled":               d.Enabled,
		"target_user_id":        d.TargetUserID,
		"secret_b64":            base64.StdEncoding.EncodeToString(d.Secret),
		"allowed_routes":        d.AllowedRoutes,
		"allowed_team_ids":      d.AllowedTeamIDs,
		"allowed_channel_ids":   d.AllowedChannelIDs,
		"skew_seconds":          d.SkewSeconds,
		"replay_window_seconds": d.ReplayWindowSeconds,
	})
	require.NoError(t, err)
	return raw
}

func TestAppRepository_ImplementsDomainRepository(t *testing.T) {
	var _ domain.AppRepository = kvstore.NewAppRepository(&plugintest.API{})
}
