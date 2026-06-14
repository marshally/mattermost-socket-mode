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
	mux.HandleFunc("/actions", func(w http.ResponseWriter, r *http.Request) {
		if !methodOnly(w, r, http.MethodPost) {
			return
		}
		writeError(w, http.StatusNotImplemented, "not_implemented", "actions are not implemented yet")
	})

	return mux
}
