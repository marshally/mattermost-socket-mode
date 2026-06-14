package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yountlabs/mattermost-socket-mode/server/app"
	"github.com/yountlabs/mattermost-socket-mode/server/domain"
)

func TestDeleteApp_Valid(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("s"), []string{"r"}))
	h := app.NewDeleteAppHandler(repo)
	require.NoError(t, h.Handle(context.Background(), "app1"))
	_, err := repo.Get(context.Background(), "app1")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestDeleteApp_NotFound(t *testing.T) {
	h := app.NewDeleteAppHandler(newMockRepo())
	assert.ErrorIs(t, h.Handle(context.Background(), "missing"), domain.ErrNotFound)
}

func TestDeleteApp_ReturnsDeleteError(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Save(context.Background(), mustApp("app1", []byte("s"), []string{"r"}))
	repo.delErr = errors.New("delete failed")
	h := app.NewDeleteAppHandler(repo)

	err := h.Handle(context.Background(), "app1")

	assert.ErrorIs(t, err, repo.delErr)
}
