package plugin

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mattermostplugin "github.com/mattermost/mattermost-server/v6/plugin"
	"github.com/mattermost/mattermost-server/v6/plugin/plugintest"
)

func TestOnActivateWiresCompositionRoot(t *testing.T) {
	p := &Plugin{
		MattermostPlugin: mattermostplugin.MattermostPlugin{
			API: &plugintest.API{},
		},
	}
	t.Cleanup(func() {
		if err := p.OnDeactivate(); err != nil {
			t.Fatalf("OnDeactivate() error = %v", err)
		}
	})

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}

	if p.handler == nil {
		t.Fatal("handler is nil")
	}
	if p.replayCache == nil {
		t.Fatal("replayCache is nil")
	}
	if p.application.Commands.RegisterApp == nil {
		t.Fatal("RegisterApp command is nil")
	}
	if p.application.Commands.UpdateApp == nil {
		t.Fatal("UpdateApp command is nil")
	}
	if p.application.Commands.DeleteApp == nil {
		t.Fatal("DeleteApp command is nil")
	}
	if p.application.Commands.ForwardAction == nil {
		t.Fatal("ForwardAction command is nil")
	}
	if p.application.Queries.GetApp == nil {
		t.Fatal("GetApp query is nil")
	}
	if p.application.Queries.ListApps == nil {
		t.Fatal("ListApps query is nil")
	}
}

func TestOnDeactivateBeforeActivationReturnsNil(t *testing.T) {
	p := &Plugin{}

	if err := p.OnDeactivate(); err != nil {
		t.Fatalf("OnDeactivate() error = %v", err)
	}
}

func TestOnDeactivateAfterActivationReturnsNil(t *testing.T) {
	p := &Plugin{
		MattermostPlugin: mattermostplugin.MattermostPlugin{
			API: &plugintest.API{},
		},
	}
	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}

	if err := p.OnDeactivate(); err != nil {
		t.Fatalf("OnDeactivate() error = %v", err)
	}
}

func TestServeHTTPBeforeActivationReturnsServiceUnavailable(t *testing.T) {
	p := &Plugin{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	rec := httptest.NewRecorder()

	p.ServeHTTP(nil, rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if rec.Body.String() == "" {
		t.Fatal("body is empty")
	}
}

func TestServeHTTPAfterDeactivationReturnsServiceUnavailable(t *testing.T) {
	p := &Plugin{
		MattermostPlugin: mattermostplugin.MattermostPlugin{
			API: &plugintest.API{},
		},
	}
	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if err := p.OnDeactivate(); err != nil {
		t.Fatalf("OnDeactivate() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(nil, rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestServeHTTPAfterActivationDelegatesToRouter(t *testing.T) {
	p := &Plugin{
		MattermostPlugin: mattermostplugin.MattermostPlugin{
			API: &plugintest.API{},
		},
	}
	t.Cleanup(func() {
		if err := p.OnDeactivate(); err != nil {
			t.Fatalf("OnDeactivate() error = %v", err)
		}
	})
	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	rec := httptest.NewRecorder()
	p.ServeHTTP(nil, rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRepeatedOnActivateReplacesReplayCache(t *testing.T) {
	p := &Plugin{
		MattermostPlugin: mattermostplugin.MattermostPlugin{
			API: &plugintest.API{},
		},
	}
	t.Cleanup(func() {
		if err := p.OnDeactivate(); err != nil {
			t.Fatalf("OnDeactivate() error = %v", err)
		}
	})
	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	firstCache := p.replayCache

	if err := p.OnActivate(); err != nil {
		t.Fatalf("second OnActivate() error = %v", err)
	}
	secondCache := p.replayCache

	if secondCache == nil {
		t.Fatal("second replayCache is nil")
	}
	if secondCache == firstCache {
		t.Fatal("replayCache was not replaced")
	}

	stopped := make(chan struct{})
	go func() {
		firstCache.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("first replayCache was not stopped before replacement")
	}
}
