package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type deleteAppHandler struct {
	repo domain.AppRepository
}

func NewDeleteAppHandler(repo domain.AppRepository) DeleteAppHandler {
	return &deleteAppHandler{repo: repo}
}

func (h *deleteAppHandler) Handle(ctx context.Context, appID string) error {
	if _, err := h.repo.Get(ctx, appID); err != nil {
		return err
	}

	return h.repo.Delete(ctx, appID)
}
