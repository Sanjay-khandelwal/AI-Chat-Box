package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	applicationauth "ai-chat-box/internal/application/auth"
	"ai-chat-box/internal/application/chat"
	applicationconversation "ai-chat-box/internal/application/conversation"
	applicationdocument "ai-chat-box/internal/application/document"
	"ai-chat-box/internal/domain/llm"
	infrastructureauth "ai-chat-box/internal/infrastructure/auth"
	infrastructureconversation "ai-chat-box/internal/infrastructure/conversation"
	infrastructuredocument "ai-chat-box/internal/infrastructure/document"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

type responderStub struct {
	response llm.Response
	err      error
}

func (stub responderStub) Respond(_ context.Context, _ llm.Prompt) (llm.Response, error) {
	return stub.response, stub.err
}

func (stub responderStub) Stream(_ context.Context, _ llm.Prompt, onChunk func(string) error) (llm.Response, error) {
	if stub.response.Text != "" {
		if err := onChunk(stub.response.Text); err != nil {
			return llm.Response{}, err
		}
	}
	return stub.response, stub.err
}

func TestChatRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, cookie := newTestRouter(t, llm.Response{Text: "hello"}, nil)
	request := authenticatedRequest(http.MethodPost, "/chat", `{"message":"hi"}`, cookie)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Body.String(); got != "{\"reply\":\"hello\",\"references\":[]}" {
		t.Errorf("body = %q, want reply JSON", got)
	}
}

func TestChatRouteAcceptsDocumentsAndReturnsCitedReferences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, cookie := newTestRouter(t, llm.Response{Text: "The API is documented [D1]."}, nil)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("message", "Summarize this document"); err != nil {
		t.Fatalf("write message field: %v", err)
	}
	file, err := writer.CreateFormFile("documents", "api.txt")
	if err != nil {
		t.Fatalf("create document field: %v", err)
	}
	if _, err := io.WriteString(file, "The API is documented."); err != nil {
		t.Fatalf("write document: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/chat", &body)
	request.AddCookie(cookie)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusOK, response.Body.String())
	}
	if got := response.Body.String(); !strings.Contains(got, `"references":[{"id":"D1","name":"api.txt","location":"document"}]`) {
		t.Errorf("body = %q, want cited document reference", got)
	}
}

func TestChatStreamRouteStreamsChunksAndCompletion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, cookie := newTestRouter(t, llm.Response{Text: "Hello in real time."}, nil)
	request := authenticatedRequest(http.MethodPost, "/chat/stream", `{"message":"hi"}`, cookie)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.HasPrefix(response.Header().Get("Content-Type"), "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", response.Header().Get("Content-Type"))
	}
	for _, event := range []string{"event: status", "event: chunk", "Hello in real time.", "event: complete"} {
		if !strings.Contains(response.Body.String(), event) {
			t.Errorf("stream body %q does not contain %q", response.Body.String(), event)
		}
	}
}

func TestConversationRoutesPersistStreamedMessages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, cookie := newTestRouter(t, llm.Response{Text: "hello back"}, nil)

	createRequest := authenticatedRequest(http.MethodPost, "/conversations", `{}`, cookie)
	createResponse := httptest.NewRecorder()
	router.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d", createResponse.Code, http.StatusCreated)
	}
	var created ConversationResponse
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created conversation: %v", err)
	}

	streamRequest := authenticatedRequest(
		http.MethodPost,
		"/conversations/"+created.ID+"/messages/stream",
		`{"message":"hello"}`,
		cookie,
	)
	streamResponse := httptest.NewRecorder()
	router.ServeHTTP(streamResponse, streamRequest)
	if streamResponse.Code != http.StatusOK || !strings.Contains(streamResponse.Body.String(), "event: complete") {
		t.Fatalf("stream status = %d, body = %s", streamResponse.Code, streamResponse.Body.String())
	}

	getRequest := authenticatedRequest(http.MethodGet, "/conversations/"+created.ID, "", cookie)
	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("get status = %d, want %d", getResponse.Code, http.StatusOK)
	}
	var stored ConversationResponse
	if err := json.Unmarshal(getResponse.Body.Bytes(), &stored); err != nil {
		t.Fatalf("decode stored conversation: %v", err)
	}
	if len(stored.Messages) != 2 ||
		stored.Messages[0].Role != "user" ||
		stored.Messages[0].Content != "hello" ||
		stored.Messages[1].Role != "assistant" ||
		stored.Messages[1].Content != "hello back" {
		t.Fatalf("stored messages = %#v, want persisted user and assistant messages", stored.Messages)
	}
}

func TestChatRouteMapsErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		serviceErr error
		wantStatus int
	}{
		{name: "invalid request", body: `not json`, wantStatus: http.StatusBadRequest},
		{name: "empty message", body: `{"message":" "}`, wantStatus: http.StatusBadRequest},
		{name: "upstream failure", body: `{"message":"hi"}`, serviceErr: errors.New("upstream unavailable"), wantStatus: http.StatusBadGateway},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router, cookie := newTestRouter(t, llm.Response{}, test.serviceErr)
			request := authenticatedRequest(http.MethodPost, "/chat", test.body, cookie)
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Errorf("status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}
}

func TestAuthRoutesRegisterLoginAndLogout(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newTestRouter(t, llm.Response{}, nil)

	registerRequest := authenticatedRequest(
		http.MethodPost,
		"/auth/register",
		`{"email":"New.User@example.com","password":"password-123"}`,
		nil,
	)
	registerResponse := httptest.NewRecorder()
	router.ServeHTTP(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("register status = %d, body = %s", registerResponse.Code, registerResponse.Body.String())
	}
	if strings.Contains(registerResponse.Body.String(), "passwordHash") {
		t.Fatal("registration response exposed the password hash")
	}
	registerCookies := registerResponse.Result().Cookies()
	if len(registerCookies) != 1 || !registerCookies[0].HttpOnly {
		t.Fatalf("register cookies = %#v, want an HttpOnly session cookie", registerCookies)
	}

	duplicateRequest := authenticatedRequest(
		http.MethodPost,
		"/auth/register",
		`{"email":"new.user@example.com","password":"password-123"}`,
		nil,
	)
	duplicateResponse := httptest.NewRecorder()
	router.ServeHTTP(duplicateResponse, duplicateRequest)
	if duplicateResponse.Code != http.StatusConflict {
		t.Errorf("duplicate registration status = %d, want %d", duplicateResponse.Code, http.StatusConflict)
	}

	loginRequest := authenticatedRequest(
		http.MethodPost,
		"/auth/login",
		`{"email":"NEW.USER@example.com","password":"password-123"}`,
		nil,
	)
	loginResponse := httptest.NewRecorder()
	router.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", loginResponse.Code, loginResponse.Body.String())
	}
	loginCookies := loginResponse.Result().Cookies()
	if len(loginCookies) != 1 {
		t.Fatalf("login cookies = %#v, want session cookie", loginCookies)
	}

	currentRequest := authenticatedRequest(http.MethodGet, "/auth/me", "", loginCookies[0])
	currentResponse := httptest.NewRecorder()
	router.ServeHTTP(currentResponse, currentRequest)
	if currentResponse.Code != http.StatusOK || !strings.Contains(currentResponse.Body.String(), "new.user@example.com") {
		t.Errorf("current user status = %d, body = %s", currentResponse.Code, currentResponse.Body.String())
	}

	logoutRequest := authenticatedRequest(http.MethodPost, "/auth/logout", "", loginCookies[0])
	logoutResponse := httptest.NewRecorder()
	router.ServeHTTP(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want %d", logoutResponse.Code, http.StatusNoContent)
	}
	expiredCookies := logoutResponse.Result().Cookies()
	if len(expiredCookies) != 1 || expiredCookies[0].MaxAge >= 0 {
		t.Errorf("logout cookies = %#v, want an expired session cookie", expiredCookies)
	}
	currentRequest = authenticatedRequest(http.MethodGet, "/auth/me", "", loginCookies[0])
	currentResponse = httptest.NewRecorder()
	router.ServeHTTP(currentResponse, currentRequest)
	if currentResponse.Code != http.StatusUnauthorized {
		t.Errorf("current user after logout status = %d, want %d", currentResponse.Code, http.StatusUnauthorized)
	}
}

func TestAuthenticationScopesConversationHistoryToUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, firstUserCookie := newTestRouter(t, llm.Response{}, nil)

	unauthenticated := httptest.NewRequest(http.MethodGet, "/conversations", nil)
	unauthenticatedResponse := httptest.NewRecorder()
	router.ServeHTTP(unauthenticatedResponse, unauthenticated)
	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want %d", unauthenticatedResponse.Code, http.StatusUnauthorized)
	}

	createRequest := authenticatedRequest(http.MethodPost, "/conversations", `{}`, firstUserCookie)
	createResponse := httptest.NewRecorder()
	router.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createResponse.Code, createResponse.Body.String())
	}
	var conversation ConversationResponse
	if err := json.Unmarshal(createResponse.Body.Bytes(), &conversation); err != nil {
		t.Fatalf("decode conversation: %v", err)
	}

	secondUserRequest := authenticatedRequest(
		http.MethodPost,
		"/auth/register",
		`{"email":"second@example.com","password":"password-456"}`,
		nil,
	)
	secondUserResponse := httptest.NewRecorder()
	router.ServeHTTP(secondUserResponse, secondUserRequest)
	if secondUserResponse.Code != http.StatusCreated {
		t.Fatalf("second user registration status = %d, body = %s", secondUserResponse.Code, secondUserResponse.Body.String())
	}
	secondUserCookies := secondUserResponse.Result().Cookies()
	if len(secondUserCookies) != 1 {
		t.Fatalf("second user cookies = %#v, want session cookie", secondUserCookies)
	}

	listRequest := authenticatedRequest(http.MethodGet, "/conversations", "", secondUserCookies[0])
	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK || strings.Contains(listResponse.Body.String(), conversation.ID) {
		t.Errorf("second user's history response = %d %s, must not contain first user's conversation", listResponse.Code, listResponse.Body.String())
	}

	getRequest := authenticatedRequest(
		http.MethodGet,
		"/conversations/"+conversation.ID,
		"",
		secondUserCookies[0],
	)
	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusNotFound {
		t.Errorf("cross-user get status = %d, want %d", getResponse.Code, http.StatusNotFound)
	}
}

func newTestRouter(t *testing.T, response llm.Response, serviceErr error) (*gin.Engine, *http.Cookie) {
	t.Helper()
	documentService := applicationdocument.NewService(infrastructuredocument.NewExtractor())
	conversationService := applicationconversation.NewService(infrastructureconversation.NewMemoryRepository())
	service := chat.NewService(responderStub{response: response, err: serviceErr}, "", documentService, conversationService)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authService := applicationauth.NewService(infrastructureauth.NewMemoryRepository())
	_, token, err := authService.Register(context.Background(), "test@example.com", "test-password")
	if err != nil {
		t.Fatalf("register test account: %v", err)
	}
	authHandler := NewAuthHandler(authService, logger, false)
	handler := NewChatHandler(service, logger)
	conversationHandler := NewConversationHandler(conversationService, service, logger)
	router := NewRouter(
		authHandler,
		authService,
		handler,
		conversationHandler,
		[]string{"http://localhost:5173"},
		logger,
	)
	return router, &http.Cookie{Name: middleware.SessionCookieName, Value: token}
}

func authenticatedRequest(method, target, body string, cookie *http.Cookie) *http.Request {
	request := httptest.NewRequest(method, target, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	return request
}
