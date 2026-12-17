package gateway

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	logging "github.com/D1sordxr/packages/log"
	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
	userErrors "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/errors"
	userVO "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/vo"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/cookie"
	httpCfg "github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/config/components/http"
	userHandler "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user"
	userMocks "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler/user/mocks"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/interceptor"
	interceptorMocks "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/interceptor/mocks"
)

const (
	testToken = "test-token"
	testEmail = "user@example.com"
)

type stubs struct {
	parser  *interceptorMocks.MocktokenParser
	useCase *userMocks.MockuseCase
}

func newGateway(t *testing.T) (*httptest.Server, stubs) {
	t.Helper()

	ctrl := gomock.NewController(t)
	s := stubs{
		parser:  interceptorMocks.NewMocktokenParser(ctrl),
		useCase: userMocks.NewMockuseCase(ctrl),
	}

	handler := userHandler.NewHandlerWithTracing(userHandler.NewHandler(s.useCase))

	auth := interceptor.NewAuth(s.parser, interceptor.PublicMethods...)
	grpcLogger := interceptor.NewLogger(logging.Discard())
	grpcErrors := interceptor.NewError(logging.Discard())
	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(
		grpcLogger.Unary(),
		grpcErrors.Unary(),
		auth.Unary(),
	))
	v1.RegisterUserServiceServer(grpcServer, handler)

	listener := bufconn.Listen(1024 * 1024)
	go func() { _ = grpcServer.Serve(listener) }()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial gRPC: %v", err)
	}

	gateway, err := NewServer(
		context.Background(),
		logging.Discard(),
		&httpCfg.Config{Port: "0", Timeout: time.Second, IdleTimeout: time.Second},
		Options{
			AllowedOrigins: []string{"http://localhost:3000"},
			Cookie:         cookie.Config{Name: "jwt", Path: "/", TTL: time.Hour},
		},
		conn,
		v1.RegisterUserServiceHandler,
	)
	if err != nil {
		t.Fatalf("build gateway: %v", err)
	}

	server := httptest.NewServer(gateway.Handler())
	t.Cleanup(func() {
		server.Close()
		_ = conn.Close()
		grpcServer.Stop()
	})

	return server, s
}

func TestLoginSetsHTTPOnlyCookie(t *testing.T) {
	t.Parallel()

	server, s := newGateway(t)
	userID := uuid.New()

	s.useCase.EXPECT().
		Login(gomock.Any(), command.LoginIn{Email: testEmail, Password: "secret"}).
		Return(command.LoginOut{
			UserID:   userID.String(),
			Username: "oleg",
			Token:    testToken,
		}, nil)

	resp, err := server.Client().Post(
		server.URL+"/v1/auth/login",
		"application/json",
		strings.NewReader(`{"email":"`+testEmail+`","password":"secret"}`),
	)
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var authCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "jwt" {
			authCookie = c
		}
	}

	if authCookie == nil {
		t.Fatal("jwt cookie was not set")
	}
	if authCookie.Value != testToken {
		t.Errorf("cookie value = %q, want %q", authCookie.Value, testToken)
	}
	if !authCookie.HttpOnly {
		t.Error("cookie is not HttpOnly")
	}
}

func TestGetCurrentUserWithoutCookieIsUnauthenticated(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Get(server.URL + "/v1/auth/me")
	if err != nil {
		t.Fatalf("me request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}

func TestCookieIsForwardedAsAuthorizationMetadata(t *testing.T) {
	t.Parallel()

	server, s := newGateway(t)
	userID := uuid.New()

	s.parser.EXPECT().
		Do(userVO.JWTToken(testToken)).
		Return(userVO.IDClaims(userID.String()), userVO.EmailClaims(testEmail), nil)

	s.useCase.EXPECT().
		Read(gomock.Any(), query.ReadIn{UserID: userID}).
		Return(query.ReadOut{User: entity.User{
			UserID:   userID,
			Username: "oleg",
			Email:    userVO.Email(testEmail),
		}}, nil)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		server.URL+"/v1/auth/me",
		nil,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "jwt", Value: testToken})

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("me request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var body struct {
		User struct {
			UserID string `json:"user_id"`
			Email  string `json:"email"`
		} `json:"user"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body.User.UserID != userID.String() {
		t.Errorf("user_id = %q, want %q", body.User.UserID, userID.String())
	}
	if body.User.Email != testEmail {
		t.Errorf("email = %q, want %q", body.User.Email, testEmail)
	}
}

func TestLogoutExpiresCookie(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Post(server.URL+"/v1/auth/logout", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("logout request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	for _, c := range resp.Cookies() {
		if c.Name == "jwt" {
			if c.MaxAge >= 0 {
				t.Errorf("MaxAge = %d, want negative", c.MaxAge)
			}

			return
		}
	}

	t.Fatal("jwt cookie was not cleared")
}

func TestRegisterRejectsInvalidEmail(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Post(
		server.URL+"/v1/auth/register",
		"application/json",
		strings.NewReader(`{"username":"oleg","email":"not-an-email","password":"secret-password"}`),
	)
	if err != nil {
		t.Fatalf("register request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}

	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Details []struct {
			Type            string `json:"@type"`
			FieldViolations []struct {
				Field       string `json:"field"`
				Reason      string `json:"reason"`
				Description string `json:"description"`
			} `json:"field_violations"`
		} `json:"details"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if len(body.Details) == 0 || len(body.Details[0].FieldViolations) == 0 {
		t.Fatalf("no field violations in response: %+v", body)
	}

	violation := body.Details[0].FieldViolations[0]
	if violation.Field != "email" {
		t.Errorf("field = %q, want %q", violation.Field, "email")
	}
	if violation.Reason == "" {
		t.Error("violation has no rule id")
	}
}

func TestRequestIDIsEchoedBack(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		server.URL+"/v1/auth/logout",
		strings.NewReader(`{}`),
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("X-Request-Id", "req-from-client")

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("logout request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if got := resp.Header.Get("X-Request-Id"); got != "req-from-client" {
		t.Errorf("X-Request-Id = %q, want %q", got, "req-from-client")
	}

	if values := resp.Header.Values("X-Request-Id"); len(values) != 1 {
		t.Errorf("X-Request-Id set %d times, want 1: %v", len(values), values)
	}
}

func TestRequestIDIsGeneratedWhenMissing(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Post(server.URL+"/v1/auth/logout", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("logout request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	requestID := resp.Header.Get("X-Request-Id")
	if requestID == "" {
		t.Fatal("X-Request-Id is missing")
	}

	if _, err = uuid.Parse(requestID); err != nil {
		t.Errorf("X-Request-Id = %q, want a uuid", requestID)
	}
}

func TestUnknownRouteIsAnsweredWithRequestID(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Get(server.URL + "/v1/does-not-exist")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}

	if resp.Header.Get("X-Request-Id") == "" {
		t.Error("X-Request-Id is missing on a request that never reached gRPC")
	}
}

func TestMalformedBodyNeverReachesUseCase(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	resp, err := server.Client().Post(
		server.URL+"/v1/auth/login",
		"application/json",
		strings.NewReader(`{"email":`),
	)
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}

	if resp.Header.Get("X-Request-Id") == "" {
		t.Error("X-Request-Id is missing on a malformed request")
	}
}

func TestCORSAllowsAndExposesRequestID(t *testing.T) {
	t.Parallel()

	server, _ := newGateway(t)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodOptions,
		server.URL+"/v1/auth/login",
		nil,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:3000")

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("preflight request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "X-Request-Id") {
		t.Errorf("Allow-Headers = %q, want X-Request-Id", resp.Header.Get("Access-Control-Allow-Headers"))
	}
	if resp.Header.Get("Access-Control-Expose-Headers") != "X-Request-Id" {
		t.Errorf("Expose-Headers = %q, want X-Request-Id", resp.Header.Get("Access-Control-Expose-Headers"))
	}
}

func TestRegisterDuplicateEmailReturnsConflict(t *testing.T) {
	t.Parallel()

	server, s := newGateway(t)

	s.useCase.EXPECT().
		Register(gomock.Any(), command.RegisterIn{
			Username: "oleg",
			Email:    testEmail,
			Password: "secret-password",
		}).
		Return(command.RegisterOut{}, userErrors.ErrUserAlreadyExists)

	resp, err := server.Client().Post(
		server.URL+"/v1/auth/register",
		"application/json",
		strings.NewReader(`{"username":"oleg","email":"`+testEmail+`","password":"secret-password"}`),
	)
	if err != nil {
		t.Fatalf("register request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusConflict)
	}
}
