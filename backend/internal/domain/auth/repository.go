package auth

import (
	"context"
	"time"
)

type Repository interface {
	CreateUserWithSession(context.Context, User, Session) (User, error)
	FindUserByEmail(context.Context, string) (User, error)
	CreateSession(context.Context, Session) error
	FindUserBySession(context.Context, string, time.Time) (User, error)
	DeleteSession(context.Context, string) error
}
