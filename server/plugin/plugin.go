package plugin

import (
	"net/http"

	mattermostplugin "github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/adapters/kvstore"
	"github.com/yountlabs/mattermost-socket-mode/server/adapters/replay"
	"github.com/yountlabs/mattermost-socket-mode/server/app"
	httpport "github.com/yountlabs/mattermost-socket-mode/server/ports/http"
	wsport "github.com/yountlabs/mattermost-socket-mode/server/ports/websocket"
)

type Plugin struct {
	mattermostplugin.MattermostPlugin
	application app.Application
	handler     http.Handler
	replayCache *replay.Cache
}

func (p *Plugin) OnActivate() error {
	if p.replayCache != nil {
		p.replayCache.Stop()
	}

	repo := kvstore.NewAppRepository(p.API)
	rc := replay.NewReplayCache()
	pub := wsport.NewPublisher(p.API)

	p.replayCache = rc
	p.application = app.Application{
		Commands: app.Commands{
			RegisterApp:   app.NewRegisterAppHandler(repo),
			UpdateApp:     app.NewUpdateAppHandler(repo),
			DeleteApp:     app.NewDeleteAppHandler(repo),
			ForwardAction: app.NewForwardActionHandler(repo, rc, pub),
		},
		Queries: app.Queries{
			GetApp:   app.NewGetAppHandler(repo),
			ListApps: app.NewListAppsHandler(repo),
		},
	}
	p.handler = httpport.NewRouter(p.application, p.API)
	return nil
}

func (p *Plugin) ServeHTTP(_ *mattermostplugin.Context, w http.ResponseWriter, r *http.Request) {
	if p.handler == nil {
		http.Error(w, "plugin is not active", http.StatusServiceUnavailable)
		return
	}
	p.handler.ServeHTTP(w, r)
}

func (p *Plugin) OnDeactivate() error {
	if p.replayCache != nil {
		p.replayCache.Stop()
	}
	p.replayCache = nil
	p.handler = nil
	return nil
}
