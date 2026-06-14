package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// UpdateAppCommand is a patch: empty string and nil/empty Secret, AllowedRoutes,
// and timing fields preserve current values. Nil Enabled, AllowedTeamIDs, and
// AllowedChannelIDs preserve; non-nil values replace, including false or empty.
type UpdateAppCommand struct {
	AppID               string
	DisplayName         string
	Enabled             *bool
	TargetUserID        string
	Secret              []byte
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

type updateAppHandler struct {
	repo domain.AppRepository
}

func NewUpdateAppHandler(repo domain.AppRepository) UpdateAppHandler {
	return &updateAppHandler{repo: repo}
}

func (h *updateAppHandler) Handle(ctx context.Context, cmd UpdateAppCommand) error {
	registered, err := h.repo.Get(ctx, cmd.AppID)
	if err != nil {
		return err
	}

	if cmd.DisplayName != "" {
		if err := registered.Rename(cmd.DisplayName); err != nil {
			return err
		}
	}
	if cmd.Enabled != nil {
		registered.SetEnabled(*cmd.Enabled)
	}
	if cmd.TargetUserID != "" {
		if err := registered.SetTargetUser(cmd.TargetUserID); err != nil {
			return err
		}
	}
	if len(cmd.Secret) > 0 {
		if err := registered.RotateSecret(cmd.Secret); err != nil {
			return err
		}
	}
	if len(cmd.AllowedRoutes) > 0 {
		if err := registered.SetAllowedRoutes(cmd.AllowedRoutes); err != nil {
			return err
		}
	}
	if cmd.AllowedTeamIDs != nil {
		if err := registered.SetAllowedTeams(cmd.AllowedTeamIDs); err != nil {
			return err
		}
	}
	if cmd.AllowedChannelIDs != nil {
		if err := registered.SetAllowedChannels(cmd.AllowedChannelIDs); err != nil {
			return err
		}
	}
	if cmd.SkewSeconds > 0 || cmd.ReplayWindowSeconds > 0 {
		skewSeconds := cmd.SkewSeconds
		if skewSeconds == 0 {
			skewSeconds = registered.SkewSeconds()
		}
		replayWindowSeconds := cmd.ReplayWindowSeconds
		if replayWindowSeconds == 0 {
			replayWindowSeconds = registered.ReplayWindowSeconds()
		}
		if err := registered.SetTiming(skewSeconds, replayWindowSeconds); err != nil {
			return err
		}
	}

	return h.repo.Save(ctx, registered)
}
