package http

import (
	"net/http"

	"github.com/mattermost/mattermost-server/v6/plugin"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
)

func NewRouter(application app.Application, api plugin.API) http.Handler {
	mux := http.NewServeMux()
	admin := &adminHandlers{application: application}

	mux.Handle("/api/v1/apps", requireSysAdmin(api, http.HandlerFunc(admin.apps)))
	mux.Handle("/api/v1/apps/", requireSysAdmin(api, http.HandlerFunc(admin.appByID)))
	mux.Handle("/actions", handleForwardAction(application))

	return mux
}
