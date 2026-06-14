package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// AppView is the read-side DTO. Secret is intentionally absent.
type AppView struct {
	AppID               string   `json:"app_id"`
	DisplayName         string   `json:"display_name"`
	Enabled             bool     `json:"enabled"`
	TargetUserID        string   `json:"target_user_id"`
	AllowedRoutes       []string `json:"allowed_routes"`
	AllowedTeamIDs      []string `json:"allowed_team_ids"`
	AllowedChannelIDs   []string `json:"allowed_channel_ids"`
	SkewSeconds         int      `json:"skew_seconds"`
	ReplayWindowSeconds int      `json:"replay_window_seconds"`
}

type getAppHandler struct {
	repo domain.AppRepository
}

func NewGetAppHandler(repo domain.AppRepository) GetAppHandler {
	return &getAppHandler{repo: repo}
}

func (h *getAppHandler) Handle(ctx context.Context, appID string) (*AppView, error) {
	registered, err := h.repo.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	return toView(registered), nil
}

func toView(a *domain.App) *AppView {
	return &AppView{
		AppID:               a.AppID(),
		DisplayName:         a.DisplayName(),
		Enabled:             a.Enabled(),
		TargetUserID:        a.TargetUserID(),
		AllowedRoutes:       a.AllowedRoutes(),
		AllowedTeamIDs:      a.AllowedTeamIDs(),
		AllowedChannelIDs:   a.AllowedChannelIDs(),
		SkewSeconds:         a.SkewSeconds(),
		ReplayWindowSeconds: a.ReplayWindowSeconds(),
	}
}
