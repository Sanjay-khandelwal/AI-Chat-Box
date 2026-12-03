package postgresmcp

import (
	"context"
	"errors"
)

var (
	ErrInvalidConnection = errors.New("invalid PostgreSQL connection")
	ErrInvalidToken      = errors.New("invalid PostgreSQL MCP token")
	ErrConnectionMissing = errors.New("PostgreSQL connection is not configured")
	ErrConnectionFailed  = errors.New("PostgreSQL connection failed")
	ErrUnavailable       = errors.New("PostgreSQL MCP is not configured")
	ErrUserNotFound      = errors.New("user not found")
)

type Configuration struct {
	Connected       bool
	TokenConfigured bool
}

type Repository interface {
	Get(context.Context, string) (Configuration, error)
	SetConnection(context.Context, string, []byte, string) (bool, error)
	RotateToken(context.Context, string, string) error
	Delete(context.Context, string) error
	ResolveConnection(context.Context, string) ([]byte, error)
	ResolveConnectionForUser(context.Context, string) ([]byte, error)
}
