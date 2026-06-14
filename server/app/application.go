package app

import (
	"context"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// Application is passed to every port. Ports call Commands or Queries;
// they never import adapters directly.
type Application struct {
	Commands Commands
	Queries  Queries
}

type Commands struct {
	RegisterApp   RegisterAppHandler
	UpdateApp     UpdateAppHandler
	DeleteApp     DeleteAppHandler
	ForwardAction ForwardActionHandler
}

type Queries struct {
	GetApp   GetAppHandler
	ListApps ListAppsHandler
}

// Handler interfaces -- one per use case.

type RegisterAppHandler interface {
	Handle(ctx context.Context, cmd RegisterAppCommand) error
}
type UpdateAppHandler interface {
	Handle(ctx context.Context, cmd UpdateAppCommand) error
}
type DeleteAppHandler interface {
	Handle(ctx context.Context, cmd DeleteAppCommand) error
}
type ForwardActionHandler interface {
	Handle(ctx context.Context, cmd ForwardActionCommand) error
}
type GetAppHandler interface {
	Handle(ctx context.Context, appID string) (*AppView, error)
}
type ListAppsHandler interface {
	Handle(ctx context.Context) ([]*AppView, error)
}

// WebSocketPublisher is the outbound port for delivering events to the target user.
// Defined here (consumer side); implemented in ports/websocket.
type WebSocketPublisher interface {
	Publish(ctx context.Context, userID string, event *domain.ActionEvent) error
}

// Placeholder use-case contracts keep the app scaffold compiling until the
// concrete command/query handlers define their real payloads.
type RegisterAppCommand struct{}
type UpdateAppCommand struct{}
type DeleteAppCommand struct{}
type ForwardActionCommand struct{}
type AppView struct{}
