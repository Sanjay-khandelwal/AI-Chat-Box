package mcpaccess

import (
	"context"
	"errors"
)

var (
	ErrInvalidToken = errors.New("invalid MCP access token")
	ErrUserNotFound = errors.New("user not found")
)

type Configuration struct {
	TokenConfigured bool
}

type Repository interface {
	Get(context.Context, string) (Configuration, error)
	SaveTokenHash(context.Context, string, string) error
	ResolveUserID(context.Context, string) (string, error)
	Delete(context.Context, string) error
}
