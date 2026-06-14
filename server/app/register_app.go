package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

var ErrAppAlreadyRegistered = errors.New("app already registered")

type RegisterAppCommand struct {
	AppID               string
	DisplayName         string
	Enabled             bool
	TargetUserID        string
	Secret              []byte
	AllowedRoutes       []string
	AllowedTeamIDs      []string
	AllowedChannelIDs   []string
	SkewSeconds         int
	ReplayWindowSeconds int
}

type registerAppHandler struct {
	repo domain.AppRepository
}

func NewRegisterAppHandler(repo domain.AppRepository) RegisterAppHandler {
	return &registerAppHandler{repo: repo}
}

func (h *registerAppHandler) Handle(ctx context.Context, cmd RegisterAppCommand) error {
	if _, err := h.repo.Get(ctx, cmd.AppID); err == nil {
		return fmt.Errorf("app %q already exists: %w", cmd.AppID, ErrAppAlreadyRegistered)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	registered, err := domain.NewApp(domain.AppConfig{
		AppID:               cmd.AppID,
		DisplayName:         cmd.DisplayName,
		Enabled:             cmd.Enabled,
		TargetUserID:        cmd.TargetUserID,
		Secret:              cmd.Secret,
		AllowedRoutes:       cmd.AllowedRoutes,
		AllowedTeamIDs:      cmd.AllowedTeamIDs,
		AllowedChannelIDs:   cmd.AllowedChannelIDs,
		SkewSeconds:         cmd.SkewSeconds,
		ReplayWindowSeconds: cmd.ReplayWindowSeconds,
	})
	if err != nil {
		return err
	}

	return h.repo.Save(ctx, registered)
}
