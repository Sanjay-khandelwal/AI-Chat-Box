package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	authdomain "ai-chat-box/internal/domain/auth"
	conversationdomain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/domain/llm"
)

func TestMigratePostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	database, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL connection: %v", err)
	}
	defer database.Close()

	if err := Migrate(ctx, database); err != nil {
		t.Fatalf("run initial migrations: %v", err)
	}
	if err := Migrate(ctx, database); err != nil {
		t.Fatalf("rerun migrations: %v", err)
	}

	for _, table := range []string{"users", "sessions", "conversations", "messages"} {
		var exists bool
		err := database.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name = $1
			)`, table).Scan(&exists)
		if err != nil {
			t.Fatalf("check table %q: %v", table, err)
		}
		if !exists {
			t.Errorf("migration did not create table %q", table)
		}
	}

	authRepository := NewAuthRepository(database)
	now := time.Now().UTC()
	user := authdomain.User{
		Email:        testTokenHash(t) + "@example.test",
		PasswordHash: "test-password-hash",
		CreatedAt:    now,
	}
	session := authdomain.Session{
		TokenHash: testTokenHash(t),
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	}
	user, err = authRepository.CreateUserWithSession(ctx, user, session)
	if err != nil {
		t.Fatalf("create user with session: %v", err)
	}
	if user.ID == "" {
		t.Fatal("PostgreSQL did not generate the user UUID")
	}
	foundUser, err := authRepository.FindUserByEmail(ctx, user.Email)
	if err != nil || foundUser.ID != user.ID {
		t.Fatalf("find persisted user: user=%+v err=%v", foundUser, err)
	}
	sessionUser, err := authRepository.FindUserBySession(ctx, session.TokenHash, now)
	if err != nil || sessionUser.ID != user.ID {
		t.Fatalf("find user by session: user=%+v err=%v", sessionUser, err)
	}

	duplicateUser := authdomain.User{
		Email:        user.Email,
		PasswordHash: "duplicate-" + testTokenHash(t),
		CreatedAt:    now,
	}
	duplicateSession := session
	duplicateSession.TokenHash = testTokenHash(t)
	if _, err := authRepository.CreateUserWithSession(ctx, duplicateUser, duplicateSession); !errors.Is(err, authdomain.ErrEmailTaken) {
		t.Fatalf("duplicate email error = %v, want %v", err, authdomain.ErrEmailTaken)
	}
	var duplicateUserCount int
	if err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE password_hash = $1", duplicateUser.PasswordHash).Scan(&duplicateUserCount); err != nil {
		t.Fatalf("check rolled-back user: %v", err)
	}
	if duplicateUserCount != 0 {
		t.Fatal("duplicate registration left a partial user record")
	}

	conversationRepository := NewConversationRepository(database)
	conversation := conversationdomain.Conversation{
		UserID:    user.ID,
		Title:     "New chat",
		CreatedAt: now,
		UpdatedAt: now,
	}
	conversation, err = conversationRepository.Create(ctx, conversation)
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	if conversation.ID == "" {
		t.Fatal("PostgreSQL did not generate the conversation UUID")
	}
	message := conversationdomain.Message{
		Role:        conversationdomain.UserRole,
		Content:     "  first   persisted message ",
		Attachments: []string{"document.pdf"},
		References:  []llm.Reference{{ID: "ref-1", Name: "document.pdf", Location: "page 1"}},
		CreatedAt:   now.Add(time.Minute),
	}
	if err := conversationRepository.AppendMessage(ctx, user.ID, conversation.ID, message); err != nil {
		t.Fatalf("append conversation message: %v", err)
	}
	persisted, err := conversationRepository.Get(ctx, user.ID, conversation.ID)
	if err != nil {
		t.Fatalf("get persisted conversation: %v", err)
	}
	if persisted.Title != "first persisted message" || len(persisted.Messages) != 1 {
		t.Fatalf("unexpected persisted conversation: %+v", persisted)
	}
	if persisted.Messages[0].ID == "" {
		t.Fatal("PostgreSQL did not generate the message UUID")
	}
	if len(persisted.Messages[0].Attachments) != 1 || len(persisted.Messages[0].References) != 1 {
		t.Fatalf("message JSON fields were not restored: %+v", persisted.Messages[0])
	}
	if persisted.Messages[0].Attachments[0] != message.Attachments[0] ||
		persisted.Messages[0].References[0] != message.References[0] {
		t.Fatalf("message JSON fields were not preserved: %+v", persisted.Messages[0])
	}
	for index := 1; index < conversationdomain.MaxMessages; index++ {
		message.Content = fmt.Sprintf("persisted message %d", index)
		message.CreatedAt = now.Add(time.Duration(index+1) * time.Minute)
		if err := conversationRepository.AppendMessage(ctx, user.ID, conversation.ID, message); err != nil {
			t.Fatalf("append message %d: %v", index+1, err)
		}
	}
	if err := conversationRepository.AppendMessage(ctx, user.ID, conversation.ID, message); !errors.Is(err, conversationdomain.ErrMessageLimit) {
		t.Fatalf("message limit error = %v, want %v", err, conversationdomain.ErrMessageLimit)
	}
	if err := conversationRepository.Delete(ctx, user.ID, conversation.ID); err != nil {
		t.Fatalf("delete conversation: %v", err)
	}
	if _, err := conversationRepository.Get(ctx, user.ID, conversation.ID); !errors.Is(err, conversationdomain.ErrNotFound) {
		t.Fatalf("get deleted conversation error = %v, want %v", err, conversationdomain.ErrNotFound)
	}

	var oldestConversationID, newestConversationID string
	for index := 0; index <= conversationdomain.MaxConversations; index++ {
		createdAt := now.Add(time.Duration(index+2) * time.Hour)
		created, err := conversationRepository.Create(ctx, conversationdomain.Conversation{
			UserID:    user.ID,
			Title:     "New chat",
			CreatedAt: createdAt,
			UpdatedAt: createdAt,
		})
		if err != nil {
			t.Fatalf("create conversation %d: %v", index+1, err)
		}
		if index == 0 {
			oldestConversationID = created.ID
		}
		newestConversationID = created.ID
	}
	summaries, err := conversationRepository.List(ctx, user.ID)
	if err != nil {
		t.Fatalf("list conversations: %v", err)
	}
	if len(summaries) != conversationdomain.MaxConversations {
		t.Fatalf("conversation count = %d, want %d", len(summaries), conversationdomain.MaxConversations)
	}
	if _, err := conversationRepository.Get(ctx, user.ID, oldestConversationID); !errors.Is(err, conversationdomain.ErrNotFound) {
		t.Fatalf("oldest trimmed conversation error = %v, want %v", err, conversationdomain.ErrNotFound)
	}

	otherUser, err := authRepository.CreateUserWithSession(ctx, authdomain.User{
		Email:        testTokenHash(t) + "@example.test",
		PasswordHash: "other-user-test-hash",
		CreatedAt:    now,
	}, authdomain.Session{
		TokenHash: testTokenHash(t),
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}
	otherUserConversations, err := conversationRepository.List(ctx, otherUser.ID)
	if err != nil {
		t.Fatalf("list second user's conversations: %v", err)
	}
	if len(otherUserConversations) != 0 {
		t.Fatalf("second user sees %d conversations, want none", len(otherUserConversations))
	}
	if _, err := conversationRepository.Get(ctx, otherUser.ID, newestConversationID); !errors.Is(err, conversationdomain.ErrNotFound) {
		t.Fatalf("cross-user get error = %v, want %v", err, conversationdomain.ErrNotFound)
	}
	if err := conversationRepository.AppendMessage(ctx, otherUser.ID, newestConversationID, conversationdomain.Message{
		Role:      conversationdomain.UserRole,
		Content:   "must not be stored",
		CreatedAt: now,
	}); !errors.Is(err, conversationdomain.ErrNotFound) {
		t.Fatalf("cross-user append error = %v, want %v", err, conversationdomain.ErrNotFound)
	}
	if err := conversationRepository.Delete(ctx, otherUser.ID, newestConversationID); !errors.Is(err, conversationdomain.ErrNotFound) {
		t.Fatalf("cross-user delete error = %v, want %v", err, conversationdomain.ErrNotFound)
	}

	if err := authRepository.DeleteSession(ctx, session.TokenHash); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := authRepository.FindUserBySession(ctx, session.TokenHash, now); !errors.Is(err, authdomain.ErrInvalidSession) {
		t.Fatalf("deleted session error = %v, want %v", err, authdomain.ErrInvalidSession)
	}
}

func testTokenHash(t *testing.T) string {
	t.Helper()
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		t.Fatalf("generate token hash: %v", err)
	}
	hash := sha256.Sum256(value[:])
	return hex.EncodeToString(hash[:])
}
