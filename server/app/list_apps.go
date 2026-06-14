package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

type listAppsHandler struct {
	repo domain.AppRepository
}

func NewListAppsHandler(repo domain.AppRepository) ListAppsHandler {
	return &listAppsHandler{repo: repo}
}

func (h *listAppsHandler) Handle(ctx context.Context) ([]*AppView, error) {
	registered, err := h.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*AppView, 0, len(registered))
	for _, a := range registered {
		views = append(views, toView(a))
	}
	return views, nil
}
