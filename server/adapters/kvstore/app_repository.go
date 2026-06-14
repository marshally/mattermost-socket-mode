package kvstore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

const IndexKey = "_apps_index_"

type storedApp struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	SecretB64           string   `json:"secret_b64"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

func AppToStored(a *domain.App) storedApp {
	d := a.Data()
	return storedApp{
		AppID:               d.AppID,
		DisplayName:         d.DisplayName,
		Enabled:             d.Enabled,
		TargetUserID:        d.TargetUserID,
		SecretB64:           base64.StdEncoding.EncodeToString(d.Secret),
		AllowedRoutes:       d.AllowedRoutes,
		AllowedTeamIDs:      d.AllowedTeamIDs,
		AllowedChannelIDs:   d.AllowedChannelIDs,
		SkewSeconds:         d.SkewSeconds,
		ReplayWindowSeconds: d.ReplayWindowSeconds,
	}
}

func storedToApp(s storedApp) (*domain.App, error) {
	secret, err := base64.StdEncoding.DecodeString(s.SecretB64)
	if err != nil {
		return nil, fmt.Errorf("decode stored app secret: %w", err)
	}
	return domain.NewApp(domain.AppConfig{
		AppID:               s.AppID,
		DisplayName:         s.DisplayName,
		Enabled:             s.Enabled,
		TargetUserID:        s.TargetUserID,
		Secret:              secret,
		AllowedRoutes:       s.AllowedRoutes,
		AllowedTeamIDs:      s.AllowedTeamIDs,
		AllowedChannelIDs:   s.AllowedChannelIDs,
		SkewSeconds:         s.SkewSeconds,
		ReplayWindowSeconds: s.ReplayWindowSeconds,
	})
}

type AppRepository struct {
	api plugin.API
}

func NewAppRepository(api plugin.API) *AppRepository {
	return &AppRepository{api: api}
}

func (r *AppRepository) Get(_ context.Context, appID string) (*domain.App, error) {
	raw, appErr := r.api.KVGet(appKey(appID))
	if appErr != nil {
		return nil, appErr
	}
	if raw == nil {
		return nil, domain.ErrNotFound
	}

	var stored storedApp
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("unmarshal stored app %q: %w", appID, err)
	}
	app, err := storedToApp(stored)
	if err != nil {
		return nil, fmt.Errorf("decode stored app %q: %w", appID, err)
	}
	return app, nil
}

func (r *AppRepository) Save(_ context.Context, app *domain.App) error {
	raw, err := json.Marshal(AppToStored(app))
	if err != nil {
		return fmt.Errorf("marshal app %q: %w", app.AppID(), err)
	}
	if appErr := r.api.KVSet(appKey(app.AppID()), raw); appErr != nil {
		return appErr
	}
	return r.updateIndex(app.AppID(), true)
}

func (r *AppRepository) Delete(ctx context.Context, appID string) error {
	if _, err := r.Get(ctx, appID); err != nil {
		return err
	}
	if appErr := r.api.KVDelete(appKey(appID)); appErr != nil {
		return appErr
	}
	return r.updateIndex(appID, false)
}

func (r *AppRepository) List(ctx context.Context) ([]*domain.App, error) {
	ids, err := r.readIndex()
	if err != nil {
		return nil, err
	}

	apps := make([]*domain.App, 0, len(ids))
	for _, id := range ids {
		app, err := r.Get(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get indexed app %q: %w", id, err)
		}
		apps = append(apps, app)
	}
	return apps, nil
}

func (r *AppRepository) readIndex() ([]string, error) {
	raw, appErr := r.api.KVGet(IndexKey)
	if appErr != nil {
		return nil, appErr
	}
	if raw == nil {
		return []string{}, nil
	}

	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, fmt.Errorf("unmarshal app index: %w", err)
	}
	return ids, nil
}

func (r *AppRepository) updateIndex(appID string, add bool) error {
	ids, err := r.readIndex()
	if err != nil {
		return err
	}

	if add {
		for _, id := range ids {
			if id == appID {
				return nil
			}
		}
		ids = append(ids, appID)
	} else {
		filtered := ids[:0]
		for _, id := range ids {
			if id != appID {
				filtered = append(filtered, id)
			}
		}
		ids = filtered
	}

	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("marshal app index: %w", err)
	}
	if appErr := r.api.KVSet(IndexKey, raw); appErr != nil {
		return appErr
	}
	return nil
}

func appKey(appID string) string {
	return "app_" + appID
}
