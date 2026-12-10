package codeexecution

import (
	"context"
	"errors"
	"testing"

	domain "ai-chat-box/internal/domain/codeexecution"
)

func TestExecuteValidatesLanguageAndSourceBeforeCallingExecutor(t *testing.T) {
	service := NewService(nil, []string{"python"}, 4, 1, 0)
	tests := []struct {
		name    string
		request domain.Request
		wantErr error
	}{
		{
			name:    "unsupported language",
			request: domain.Request{AccountID: "test-account", Language: "go", Source: "package main"},
			wantErr: ErrUnsupportedLanguage,
		},
		{
			name:    "empty source",
			request: domain.Request{AccountID: "test-account", Language: domain.Python, Source: " \n"},
			wantErr: ErrEmptySource,
		},
		{
			name:    "source over limit",
			request: domain.Request{AccountID: "test-account", Language: domain.Python, Source: "12345"},
			wantErr: ErrSourceTooLarge,
		},
		{
			name:    "invalid UTF-8",
			request: domain.Request{AccountID: "test-account", Language: domain.Python, Source: string([]byte{0xff})},
			wantErr: ErrEmptySource,
		},
	}
	tests = append(tests, struct {
		name    string
		request domain.Request
		wantErr error
	}{
		name:    "missing authenticated account",
		request: domain.Request{Language: domain.Python, Source: "print('ok')"},
		wantErr: ErrMissingAccountID,
	})
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.Execute(context.Background(), test.request)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Execute() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}
