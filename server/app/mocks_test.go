package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

// mockRepo is a hand-written mock of domain.AppRepository.
type mockRepo struct {
	apps    map[string]*domain.App
	saveErr error
	getErr  error
	delErr  error
	listErr error
}

func newMockRepo() *mockRepo {
	return &mockRepo{apps: map[string]*domain.App{}}
}

func cloneApp(a *domain.App) *domain.App {
	cloned, err := domain.NewApp(a.Data())
	if err != nil {
		panic(err)
	}
	return cloned
}

func (m *mockRepo) Get(_ context.Context, appID string) (*domain.App, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	a, ok := m.apps[appID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneApp(a), nil
}

func (m *mockRepo) Save(_ context.Context, app *domain.App) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.apps[app.AppID()] = cloneApp(app)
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
	if m.listErr != nil {
		return nil, m.listErr
	}
	out := make([]*domain.App, 0, len(m.apps))
	for _, a := range m.apps {
		out = append(out, cloneApp(a))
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
type publishedEvent struct {
	userID string
	event  *domain.ActionEvent
}

type mockPublisher struct {
	published []publishedEvent
	err       error
}

func (m *mockPublisher) Publish(_ context.Context, userID string, event *domain.ActionEvent) error {
	if m.err != nil {
		return m.err
	}
	m.published = append(m.published, publishedEvent{userID: userID, event: event})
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

func TestMockRepoStoresAndReturnsClones(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	original := mustApp("app", []byte("secret"), []string{"route"})

	if err := repo.Save(ctx, original); err != nil {
		t.Fatalf("save app: %v", err)
	}

	if err := original.SetTargetUser("mutated-after-save"); err != nil {
		t.Fatalf("mutate original app: %v", err)
	}

	got, err := repo.Get(ctx, "app")
	if err != nil {
		t.Fatalf("get app: %v", err)
	}
	if got == original {
		t.Fatal("Get returned the same pointer passed to Save")
	}
	if got.TargetUserID() != "target-user" {
		t.Fatalf("Get returned mutation made after Save, target user = %q", got.TargetUserID())
	}

	if err := got.SetTargetUser("mutated-after-get"); err != nil {
		t.Fatalf("mutate returned app: %v", err)
	}

	gotAgain, err := repo.Get(ctx, "app")
	if err != nil {
		t.Fatalf("get app again: %v", err)
	}
	if gotAgain == got {
		t.Fatal("Get returned the same pointer on repeated reads")
	}
	if gotAgain.TargetUserID() != "target-user" {
		t.Fatalf("Get returned mutation made to previous read, target user = %q", gotAgain.TargetUserID())
	}

	listed, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("List returned %d apps, want 1", len(listed))
	}
	if listed[0] == gotAgain {
		t.Fatal("List returned the same pointer as Get")
	}
	if listed[0].TargetUserID() != "target-user" {
		t.Fatalf("List returned mutated app, target user = %q", listed[0].TargetUserID())
	}
}

func TestMockPublisherRecordsTargetUser(t *testing.T) {
	publisher := &mockPublisher{}
	event := &domain.ActionEvent{EnvelopeID: "env"}

	if err := publisher.Publish(context.Background(), "target-user", event); err != nil {
		t.Fatalf("publish event: %v", err)
	}

	if len(publisher.published) != 1 {
		t.Fatalf("published %d events, want 1", len(publisher.published))
	}
	if publisher.published[0].userID != "target-user" {
		t.Fatalf("published userID = %q, want target-user", publisher.published[0].userID)
	}
	if publisher.published[0].event != event {
		t.Fatal("published event was not recorded")
	}
}
