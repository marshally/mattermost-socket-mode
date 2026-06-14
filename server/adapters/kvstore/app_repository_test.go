package kvstore

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestAppRepository_SaveAndGet(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustJSON(t, AppToStored(app))
	emptyIndex := mustJSON(t, []string{})

	api.On("KVSet", "app_app1", mock.Anything).Run(func(args mock.Arguments) {
		raw := args.Get(1).([]byte)
		var stored map[string]any
		require.NoError(t, json.Unmarshal(raw, &stored))
		assert.Equal(t, "c2VjcmV0LWFwcDE=", stored["secret_b64"])
		assert.NotContains(t, stored, "secret")
		assert.Equal(t, appBytes, raw)
	}).Return(nil).Once()
	api.On("KVGet", IndexKey).Return(emptyIndex, nil).Once()
	api.On("KVSet", IndexKey, mustJSON(t, []string{"app1"})).Return(nil).Once()
	api.On("KVGet", "app_app1").Return(appBytes, nil).Once()

	repo := NewAppRepository(api)
	require.NoError(t, repo.Save(context.Background(), app))

	got, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, app.Data(), got.Data())
	api.AssertExpectations(t)
}

func TestAppRepository_Get_NotFound(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_missing").Return(nil, nil).Once()

	repo := NewAppRepository(api)
	_, err := repo.Get(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Delete(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustJSON(t, AppToStored(app))

	api.On("KVGet", "app_app1").Return(appBytes, nil).Once()
	api.On("KVDelete", "app_app1").Return(nil).Once()
	api.On("KVGet", IndexKey).Return(mustJSON(t, []string{"app1"}), nil).Once()
	api.On("KVSet", IndexKey, mustJSON(t, []string{})).Return(nil).Once()

	repo := NewAppRepository(api)
	require.NoError(t, repo.Delete(context.Background(), "app1"))
	api.AssertExpectations(t)
}

func TestAppRepository_List_ReadsIndexAndReturnsAllApps(t *testing.T) {
	api := &plugintest.API{}
	app1 := mustApp(t, "app1")
	app2 := mustApp(t, "app2")

	api.On("KVGet", IndexKey).Return(mustJSON(t, []string{"app1", "app2"}), nil).Once()
	api.On("KVGet", "app_app1").Return(mustJSON(t, AppToStored(app1)), nil).Once()
	api.On("KVGet", "app_app2").Return(mustJSON(t, AppToStored(app2)), nil).Once()

	repo := NewAppRepository(api)
	got, err := repo.List(context.Background())

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, app1.Data(), got[0].Data())
	assert.Equal(t, app2.Data(), got[1].Data())
	api.AssertExpectations(t)
}

func TestAppRepository_Save_DoesNotDuplicateIndexID(t *testing.T) {
	api := &plugintest.API{}
	app := mustApp(t, "app1")
	appBytes := mustJSON(t, AppToStored(app))

	api.On("KVSet", "app_app1", appBytes).Return(nil).Once()
	api.On("KVGet", IndexKey).Return(mustJSON(t, []string{"app1"}), nil).Once()

	repo := NewAppRepository(api)
	require.NoError(t, repo.Save(context.Background(), app))
	api.AssertNotCalled(t, "KVSet", IndexKey, mock.Anything)
	api.AssertExpectations(t)
}

func TestAppRepository_DeleteMissing_ReturnsNotFound(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_missing").Return(nil, nil).Once()

	repo := NewAppRepository(api)
	err := repo.Delete(context.Background(), "missing")

	assert.ErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Get_CorruptStoredSecretReturnsError(t *testing.T) {
	api := &plugintest.API{}
	raw := []byte(`{"app_id":"app1","target_user_id":"uid","secret_b64":"not base64!","allowed_routes":["r"]}`)
	api.On("KVGet", "app_app1").Return(raw, nil).Once()

	repo := NewAppRepository(api)
	_, err := repo.Get(context.Background(), "app1")

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrNotFound)
	api.AssertExpectations(t)
}

func TestAppRepository_Get_CorruptJSONReturnsError(t *testing.T) {
	api := &plugintest.API{}
	api.On("KVGet", "app_app1").Return([]byte(`{"app_id":`), nil).Once()

	repo := NewAppRepository(api)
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

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
