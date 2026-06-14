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

func TestRegisterApp_Valid(t *testing.T) {
	repo := newMockRepo()
	h := app.NewRegisterAppHandler(repo)
	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("secret"), AllowedRoutes: []string{"r"},
	})
	require.NoError(t, err)
	saved, err := repo.Get(context.Background(), "app1")
	require.NoError(t, err)
	assert.Equal(t, "app1", saved.AppID())
}

func TestRegisterApp_InvalidConfig(t *testing.T) {
	h := app.NewRegisterAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.RegisterAppCommand{}) // missing AppID
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestRegisterApp_MissingTargetUser(t *testing.T) {
	h := app.NewRegisterAppHandler(newMockRepo())
	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})
	assert.ErrorIs(t, err, domain.ErrInvalidApp)
}

func TestRegisterApp_DuplicateID(t *testing.T) {
	repo := newMockRepo()
	h := app.NewRegisterAppHandler(repo)
	cmd := app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	}
	require.NoError(t, h.Handle(context.Background(), cmd))
	// second registration with same ID should fail
	err := h.Handle(context.Background(), cmd)
	assert.ErrorIs(t, err, app.ErrAppAlreadyRegistered)
	assert.False(t, errors.Is(err, domain.ErrInvalidApp))
}

func TestRegisterApp_ReturnsGetErrorWhenDuplicatePreflightFails(t *testing.T) {
	repo := newMockRepo()
	repo.getErr = errors.New("get failed")
	h := app.NewRegisterAppHandler(repo)

	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})

	assert.ErrorIs(t, err, repo.getErr)
}

func TestRegisterApp_ReturnsSaveError(t *testing.T) {
	repo := newMockRepo()
	repo.saveErr = errors.New("save failed")
	h := app.NewRegisterAppHandler(repo)

	err := h.Handle(context.Background(), app.RegisterAppCommand{
		AppID: "app1", TargetUserID: "target-user", Secret: []byte("s"), AllowedRoutes: []string{"r"},
	})

	assert.ErrorIs(t, err, repo.saveErr)
}
