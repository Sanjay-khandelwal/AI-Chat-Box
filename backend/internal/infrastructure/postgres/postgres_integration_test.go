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
	postgresmcpdomain "ai-chat-box/internal/domain/postgresmcp"
	usagedomain "ai-chat-box/internal/domain/usage"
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

	for _, table := range []string{
		"users", "sessions", "conversations", "messages",
		"credit_periods", "credit_reservations", "credit_usage", "postgres_mcp_connections",
		"google_sheets_service_accounts", "mcp_access_tokens", "generated_documents",
	} {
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
	generatedDocumentStore := NewGeneratedDocumentStore(database)
	testGeneratedDocument := llm.GeneratedDocument{
		ID:          "0123456789abcdef0123456789abcdef",
		Name:        "project-report.pdf",
		Format:      "pdf",
		ContentType: "application/pdf",
		Data:        []byte("%PDF-1.4 test"),
	}
	if err := generatedDocumentStore.Save(ctx, user.ID, "", testGeneratedDocument); err != nil {
		t.Fatalf("save generated document: %v", err)
	}
	storedDocument, err := generatedDocumentStore.Get(ctx, user.ID, testGeneratedDocument.ID)
	if err != nil || string(storedDocument.Data) != string(testGeneratedDocument.Data) {
		t.Fatalf("load generated document: document=%+v err=%v", storedDocument, err)
	}
	if _, err := generatedDocumentStore.Get(ctx, "00000000-0000-0000-0000-000000000000", testGeneratedDocument.ID); !errors.Is(err, llm.ErrGeneratedDocumentNotFound) {
		t.Fatalf("load another owner's generated document error = %v, want not found", err)
	}
	var initialAllowance, initialUsed, initialReserved int64
	if err := database.QueryRowContext(ctx, `
		SELECT allowance_units, used_units, reserved_units
		FROM credit_periods
		WHERE user_id = $1 AND period_start = $2`,
		user.ID, monthStart(now),
	).Scan(&initialAllowance, &initialUsed, &initialReserved); err != nil {
		t.Fatalf("load registration credit grant: %v", err)
	}
	if initialAllowance != monthlyAllowance || initialUsed != 0 || initialReserved != 0 {
		t.Fatalf("unexpected registration credit grant: allowance=%d used=%d reserved=%d",
			initialAllowance, initialUsed, initialReserved)
	}
	foundUser, err := authRepository.FindUserByEmail(ctx, user.Email)
	if err != nil || foundUser.ID != user.ID {
		t.Fatalf("find persisted user: user=%+v err=%v", foundUser, err)
	}
	sessionUser, err := authRepository.FindUserBySession(ctx, session.TokenHash, now)
	if err != nil || sessionUser.ID != user.ID {
		t.Fatalf("find user by session: user=%+v err=%v", sessionUser, err)
	}
	googleSheetsRepository := NewGoogleSheetsRepository(database)
	googleKeyCiphertext := []byte("encrypted-service-account-key")
	if err := googleSheetsRepository.SaveCredentials(
		ctx, user.ID, googleKeyCiphertext, "sheets@example.iam.gserviceaccount.com",
	); err != nil {
		t.Fatalf("save Google Sheets service-account key: %v", err)
	}
	googleConfiguration, err := googleSheetsRepository.Get(ctx, user.ID)
	if err != nil || !googleConfiguration.Configured || googleConfiguration.Connected ||
		googleConfiguration.ServiceAccountEmail != "sheets@example.iam.gserviceaccount.com" {
		t.Fatalf("load Google Sheets settings: configuration=%+v err=%v", googleConfiguration, err)
	}
	resolvedGoogleKey, err := googleSheetsRepository.ResolveCredentials(ctx, user.ID)
	if err != nil || string(resolvedGoogleKey) != string(googleKeyCiphertext) {
		t.Fatalf("resolve Google service-account key: ciphertext=%q err=%v", resolvedGoogleKey, err)
	}
	if err := googleSheetsRepository.SaveSpreadsheet(ctx, user.ID, "sheet-id", "Test sheet"); err != nil {
		t.Fatalf("save selected Google spreadsheet: %v", err)
	}
	googleConfiguration, err = googleSheetsRepository.Get(ctx, user.ID)
	if err != nil || !googleConfiguration.Connected || googleConfiguration.SpreadsheetID != "sheet-id" {
		t.Fatalf("load selected Google spreadsheet: configuration=%+v err=%v", googleConfiguration, err)
	}
	postgresMCPRepository := NewPostgresMCPRepository(database)
	connectionCiphertext := []byte("encrypted-user-connection")
	firstMCPTokenHash := testTokenHash(t)
	tokenCreated, err := postgresMCPRepository.SetConnection(
		ctx, user.ID, connectionCiphertext, firstMCPTokenHash,
	)
	if err != nil || !tokenCreated {
		t.Fatalf("save first PostgreSQL MCP connection: tokenCreated=%t err=%v", tokenCreated, err)
	}
	connectionSettings, err := postgresMCPRepository.Get(ctx, user.ID)
	if err != nil || !connectionSettings.Connected || !connectionSettings.TokenConfigured {
		t.Fatalf("load PostgreSQL MCP settings: settings=%+v err=%v", connectionSettings, err)
	}
	resolvedCiphertext, err := postgresMCPRepository.ResolveConnection(ctx, firstMCPTokenHash)
	if err != nil || string(resolvedCiphertext) != string(connectionCiphertext) {
		t.Fatalf("resolve PostgreSQL MCP connection: ciphertext=%q err=%v", resolvedCiphertext, err)
	}
	secondMCPTokenHash := testTokenHash(t)
	if err := postgresMCPRepository.RotateToken(ctx, user.ID, secondMCPTokenHash); err != nil {
		t.Fatalf("rotate PostgreSQL MCP token: %v", err)
	}
	if _, err := postgresMCPRepository.ResolveConnection(ctx, firstMCPTokenHash); !errors.Is(err, postgresmcpdomain.ErrInvalidToken) {
		t.Fatalf("old PostgreSQL MCP token error = %v, want invalid token", err)
	}
	if err := postgresMCPRepository.Delete(ctx, user.ID); err != nil {
		t.Fatalf("delete PostgreSQL MCP connection: %v", err)
	}
	if err := googleSheetsRepository.Delete(ctx, user.ID); err != nil {
		t.Fatalf("delete Google Sheets connection: %v", err)
	}
	googleConfiguration, err = googleSheetsRepository.Get(ctx, user.ID)
	if err != nil || googleConfiguration.Configured {
		t.Fatalf("Google Sheets settings after disconnect: configuration=%+v err=%v",
			googleConfiguration, err)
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
	conversationDocument := llm.GeneratedDocument{
		ID:             "fedcba9876543210fedcba9876543210",
		ConversationID: conversation.ID,
		Name:           "conversation-report.pdf",
		Format:         "pdf",
		ContentType:    "application/pdf",
		Data:           []byte("%PDF-1.4 conversation"),
	}
	if err := generatedDocumentStore.Save(ctx, user.ID, conversation.ID, conversationDocument); err != nil {
		t.Fatalf("save conversation generated document: %v", err)
	}
	storedConversationDocument, err := generatedDocumentStore.Get(ctx, user.ID, conversationDocument.ID)
	if err != nil || storedConversationDocument.ConversationID != conversation.ID {
		t.Fatalf("load conversation generated document: document=%+v err=%v", storedConversationDocument, err)
	}
	message := conversationdomain.Message{
		Role:        conversationdomain.UserRole,
		Content:     "  first   persisted message ",
		Attachments: []string{"document.pdf"},
		References:  []llm.Reference{{ID: "ref-1", Name: "document.pdf", Location: "page 1"}},
		Documents: []conversationdomain.Document{{
			ID: conversationDocument.ID, ConversationID: conversation.ID,
			Name: conversationDocument.Name, Format: conversationDocument.Format,
		}},
		CreatedAt: now.Add(time.Minute),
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
	if len(persisted.Messages[0].Attachments) != 1 || len(persisted.Messages[0].References) != 1 ||
		len(persisted.Messages[0].Documents) != 1 {
		t.Fatalf("message JSON fields were not restored: %+v", persisted.Messages[0])
	}
	if persisted.Messages[0].Attachments[0] != message.Attachments[0] ||
		persisted.Messages[0].References[0] != message.References[0] ||
		persisted.Messages[0].Documents[0] != message.Documents[0] {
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
	usageRepository := NewUsageRepository(database)
	usageSummary, err := usageRepository.Summary(ctx, user.ID, now)
	if err != nil {
		t.Fatalf("load initial credit balance: %v", err)
	}
	if usageSummary.Allowance != 50 || usageSummary.Remaining != 50 {
		t.Fatalf("initial credit balance = %+v, want 50 credits", usageSummary)
	}
	reservation, err := usageRepository.Reserve(ctx, user.ID, 900, 100, now)
	if err != nil {
		t.Fatalf("reserve credits: %v", err)
	}
	if err := usageRepository.Extend(ctx, reservation, 50, 25); err != nil {
		t.Fatalf("extend credits: %v", err)
	}
	if err := usageRepository.Settle(ctx, reservation, 950, 125, "test-model"); err != nil {
		t.Fatalf("settle credits: %v", err)
	}
	usageSummary, err = usageRepository.Summary(ctx, user.ID, now)
	if err != nil {
		t.Fatalf("load charged usage summary: %v", err)
	}
	if usageSummary.Used != 0.1075 || usageSummary.Remaining != 49.8925 ||
		usageSummary.InputTokens != 950 || usageSummary.OutputTokens != 125 ||
		len(usageSummary.Entries) != 1 {
		t.Fatalf("unexpected charged usage summary: %+v", usageSummary)
	}
	if _, err := usageRepository.Reserve(ctx, user.ID, 499001, 0, now); !errors.Is(err, usagedomain.ErrInsufficientCredits) {
		t.Fatalf("over-limit reservation error = %v, want %v", err, usagedomain.ErrInsufficientCredits)
	}
	nextMonth, err := usageRepository.Summary(ctx, user.ID, now.AddDate(0, 1, 0))
	if err != nil {
		t.Fatalf("load next month's credits: %v", err)
	}
	if nextMonth.Allowance != 50 || nextMonth.Used != 0 || nextMonth.Remaining != 50 {
		t.Fatalf("unexpected next month's credit balance: %+v", nextMonth)
	}
	otherUserUsage, err := usageRepository.Summary(ctx, otherUser.ID, now)
	if err != nil {
		t.Fatalf("load second user's credits: %v", err)
	}
	if otherUserUsage.Remaining != 50 || otherUserUsage.Used != 0 {
		t.Fatalf("credit usage was not isolated per user: %+v", otherUserUsage)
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
