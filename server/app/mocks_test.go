package app_test

import (
	"context"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// mockRepo is a hand-written mock of domain.AppRepository.
type mockRepo struct {
	apps    map[string]*domain.App
	saveErr error
	getErr  error
	delErr  error
}

func newMockRepo() *mockRepo {
	return &mockRepo{apps: map[string]*domain.App{}}
}

func (m *mockRepo) Get(_ context.Context, appID string) (*domain.App, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	a, ok := m.apps[appID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return a, nil
}

func (m *mockRepo) Save(_ context.Context, app *domain.App) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.apps[app.AppID()] = app
	return nil
}

func (m *mockRepo) Delete(_ context.Context, appID string) error {
	if m.delErr != nil {
		return m.delErr
	}
	if _, ok := m.apps[appID]; !ok {
		return domain.ErrNotFound
	}
	delete(m.apps, appID)
	return nil
}

func (m *mockRepo) List(_ context.Context) ([]*domain.App, error) {
	out := make([]*domain.App, 0, len(m.apps))
	for _, a := range m.apps {
		out = append(out, a)
	}
	return out, nil
}

// mockReplay is a hand-written mock of domain.ReplayCache.
type mockReplay struct {
	seen    map[string]bool
	seenErr error
	markErr error
}

func newMockReplay() *mockReplay {
	return &mockReplay{seen: map[string]bool{}}
}

func (m *mockReplay) Seen(_ context.Context, appID, envelopeID string) (bool, error) {
	if m.seenErr != nil {
		return false, m.seenErr
	}
	return m.seen[appID+"|"+envelopeID], nil
}

func (m *mockReplay) Mark(_ context.Context, appID, envelopeID string, _ time.Time) error {
	if m.markErr != nil {
		return m.markErr
	}
	m.seen[appID+"|"+envelopeID] = true
	return nil
}

// mockPublisher is a hand-written mock of app.WebSocketPublisher.
type mockPublisher struct {
	published []*domain.ActionEvent
	err       error
}

func (m *mockPublisher) Publish(_ context.Context, _ string, event *domain.ActionEvent) error {
	if m.err != nil {
		return m.err
	}
	m.published = append(m.published, event)
	return nil
}

// helpers

func mustApp(appID string, secret []byte, routes []string) *domain.App {
	a, err := domain.NewApp(domain.AppConfig{
		AppID: appID, Secret: secret, AllowedRoutes: routes,
		TargetUserID: "target-user",
	})
	if err != nil {
		panic(err)
	}
	return a
}
