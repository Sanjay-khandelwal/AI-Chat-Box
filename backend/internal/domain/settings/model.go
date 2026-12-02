package settings

import (
	"context"
	"errors"
)

const MaxSystemPromptCharacters = 12_000

var (
	ErrInvalidSystemPrompt = errors.New("system prompt is invalid")
	ErrUserNotFound        = errors.New("user not found")
)

type Configuration struct {
	SystemPrompt string
}

type Repository interface {
	Get(context.Context, string) (Configuration, error)
	Set(context.Context, string, string) (Configuration, error)
}
