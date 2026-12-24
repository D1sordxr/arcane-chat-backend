package errors_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	grpcerrors "github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/errors"
)

func extractDetails(t *testing.T, err error) (*errdetails.ErrorInfo, *errdetails.BadRequest) {
	t.Helper()

	st, ok := status.FromError(err)
	if !ok {
		t.Fatalf("expected gRPC status error, got %v", err)
	}

	var (
		info *errdetails.ErrorInfo
		bad  *errdetails.BadRequest
	)

	for _, detail := range st.Details() {
		switch d := detail.(type) {
		case *errdetails.ErrorInfo:
			info = d
		case *errdetails.BadRequest:
			bad = d
		}
	}

	return info, bad
}

func TestMapErrorNil(t *testing.T) {
	t.Parallel()

	if got := grpcerrors.MapError(nil); got != nil {
		t.Fatalf("MapError(nil) = %v, want nil", got)
	}
}

func TestMapErrorPreservesExistingStatus(t *testing.T) {
	t.Parallel()

	original := grpcerrors.New(
		codes.PermissionDenied,
		grpcerrors.ReasonForbiddenUserScope,
		"cannot list another user's chats",
	)
	wrapped := fmt.Errorf("user.UseCase.ChatIDs: %w", original)

	mapped := grpcerrors.MapError(wrapped)
	st := status.Convert(mapped)
	if st.Code() != codes.PermissionDenied {
		t.Fatalf("code = %v, want PermissionDenied", st.Code())
	}
	if st.Message() != "cannot list another user's chats" {
		t.Fatalf("message = %q", st.Message())
	}

	info, _ := extractDetails(t, mapped)
	if info == nil || info.GetReason() != grpcerrors.ReasonForbiddenUserScope || info.GetDomain() != grpcerrors.Domain {
		t.Fatalf("ErrorInfo = %+v", info)
	}
}

func TestMapErrorDomainAndStripsOpChain(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		err       error
		wantCode  codes.Code
		wantReas  string
		wantMsg   string
		wantField string
	}{
		{
			name:     "canceled",
			err:      context.Canceled,
			wantCode: codes.Canceled,
			wantReas: grpcerrors.ReasonRequestCanceled,
			wantMsg:  "request canceled",
		},
		{
			name:     "deadline_exceeded",
			err:      context.DeadlineExceeded,
			wantCode: codes.DeadlineExceeded,
			wantReas: grpcerrors.ReasonRequestTimeout,
			wantMsg:  "request timeout",
		},
		{
			name:     "user_not_found",
			err:      domainUser.ErrDoesNotExist,
			wantCode: codes.NotFound,
			wantReas: grpcerrors.ReasonUserNotFound,
			wantMsg:  "user not found",
		},
		{
			name:     "user_already_exists",
			err:      domainUser.ErrAlreadyExists,
			wantCode: codes.AlreadyExists,
			wantReas: grpcerrors.ReasonUserAlreadyExists,
			wantMsg:  "user already exists",
		},
		{
			name:     "users_not_found",
			err:      domainUser.ErrNotAllExist,
			wantCode: codes.NotFound,
			wantReas: grpcerrors.ReasonUsersNotFound,
			wantMsg:  "some users do not exist",
		},
		{
			name:      "invalid_email_format",
			err:       domainUser.ErrInvalidEmailFormat,
			wantCode:  codes.InvalidArgument,
			wantReas:  grpcerrors.ReasonInvalidEmail,
			wantMsg:   "invalid email address",
			wantField: "email",
		},
		{
			name:      "invalid_email_length",
			err:       domainUser.ErrInvalidEmailLength,
			wantCode:  codes.InvalidArgument,
			wantReas:  grpcerrors.ReasonInvalidEmail,
			wantMsg:   "invalid email address",
			wantField: "email",
		},
		{
			name:      "invalid_voice_object",
			err:       domainMessage.ErrInvalidVoiceObject,
			wantCode:  codes.InvalidArgument,
			wantReas:  grpcerrors.ReasonInvalidVoiceObject,
			wantMsg:   "invalid voice object key",
			wantField: "object_key",
		},
		{
			name:     "invalid_credentials",
			err:      domainUser.ErrInvalidCredentials,
			wantCode: codes.Unauthenticated,
			wantReas: grpcerrors.ReasonInvalidCredentials,
			wantMsg:  "invalid credentials",
		},
		{
			name:     "bcrypt_mismatch",
			err:      bcrypt.ErrMismatchedHashAndPassword,
			wantCode: codes.Unauthenticated,
			wantReas: grpcerrors.ReasonInvalidCredentials,
			wantMsg:  "invalid credentials",
		},
		{
			name:     "chat_access_denied",
			err:      domainChat.ErrAccessDenied,
			wantCode: codes.PermissionDenied,
			wantReas: grpcerrors.ReasonChatAccessDenied,
			wantMsg:  "chat access denied",
		},
		{
			name:     "chat_member_exists",
			err:      domainChat.ErrMemberExists,
			wantCode: codes.AlreadyExists,
			wantReas: grpcerrors.ReasonChatMemberExists,
			wantMsg:  "user is already a chat member",
		},
		{
			name:      "chat_short_name",
			err:       domainChat.ErrShortName,
			wantCode:  codes.InvalidArgument,
			wantReas:  grpcerrors.ReasonInvalidChatName,
			wantMsg:   "chat name is required",
			wantField: "name",
		},
		{
			name:      "chat_invalid_members_len",
			err:       domainChat.ErrInvalidMembersLen,
			wantCode:  codes.InvalidArgument,
			wantReas:  grpcerrors.ReasonInvalidChatMembers,
			wantMsg:   "chat requires at least one other member",
			wantField: "member_ids",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			wrapped := fmt.Errorf("chat.UseCase.Create: postgres.ChatStore.Create: %w", tc.err)
			mapped := grpcerrors.MapError(wrapped)

			st := status.Convert(mapped)
			if st.Code() != tc.wantCode {
				t.Fatalf("code = %v, want %v", st.Code(), tc.wantCode)
			}
			if st.Message() != tc.wantMsg {
				t.Fatalf("message = %q, want %q", st.Message(), tc.wantMsg)
			}
			if strings.Contains(st.Message(), "UseCase") || strings.Contains(st.Message(), "Store") {
				t.Fatalf("internal op leaked in message: %q", st.Message())
			}

			info, bad := extractDetails(t, mapped)
			if info == nil {
				t.Fatal("missing ErrorInfo detail")
			}
			if info.GetReason() != tc.wantReas || info.GetDomain() != grpcerrors.Domain {
				t.Errorf("ErrorInfo = (%q, %q), want (%q, %q)", info.GetReason(), info.GetDomain(), tc.wantReas, grpcerrors.Domain)
			}

			if tc.wantField != "" {
				if bad == nil || len(bad.GetFieldViolations()) != 1 {
					t.Fatalf("BadRequest = %+v, want 1 field violation", bad)
				}
				v := bad.GetFieldViolations()[0]
				if v.GetField() != tc.wantField || v.GetDescription() == "" || v.GetReason() == "" {
					t.Errorf("FieldViolation = %+v, want field=%q with reason and description", v, tc.wantField)
				}
			} else if bad != nil {
				t.Errorf("unexpected BadRequest detail: %+v", bad)
			}
		})
	}
}

func TestMapErrorValidation(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("user.UseCase.Register: %w", &validate.Error{
		Violations: []validate.FieldViolation{
			{Field: "email", Rule: "string.email", Message: "value must be a valid email address"},
			{Field: "password", Rule: "string.min_len", Message: "value length must be at least 8 characters"},
		},
	})

	mapped := grpcerrors.MapError(err)
	st := status.Convert(mapped)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", st.Code())
	}

	wantMsg := "email: value must be a valid email address; password: value length must be at least 8 characters"
	if st.Message() != wantMsg {
		t.Fatalf("message = %q, want %q", st.Message(), wantMsg)
	}

	info, bad := extractDetails(t, mapped)
	if info == nil || info.GetReason() != grpcerrors.ReasonValidationFailed || info.GetDomain() != grpcerrors.Domain {
		t.Fatalf("ErrorInfo = %+v", info)
	}
	if bad == nil || len(bad.GetFieldViolations()) != 2 {
		t.Fatalf("BadRequest = %+v, want 2 violations", bad)
	}
	if bad.GetFieldViolations()[0].GetField() != "email" || bad.GetFieldViolations()[0].GetReason() != "string.email" {
		t.Errorf("violation[0] = %+v", bad.GetFieldViolations()[0])
	}
	if bad.GetFieldViolations()[1].GetField() != "password" || bad.GetFieldViolations()[1].GetReason() != "string.min_len" {
		t.Errorf("violation[1] = %+v", bad.GetFieldViolations()[1])
	}
}

func TestMapErrorUnknownHidesInternalDetails(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("user.UseCase.Read: postgres.UserStore.ByID: %w", errors.New("pq: relation users locked"))
	mapped := grpcerrors.MapError(err)

	st := status.Convert(mapped)
	if st.Code() != codes.Internal {
		t.Fatalf("code = %v, want Internal", st.Code())
	}
	if st.Message() != "internal error" {
		t.Fatalf("message = %q, want internal error", st.Message())
	}

	info, bad := extractDetails(t, mapped)
	if info == nil || info.GetReason() != grpcerrors.ReasonInternal || info.GetDomain() != grpcerrors.Domain {
		t.Fatalf("ErrorInfo = %+v", info)
	}
	if bad != nil {
		t.Fatalf("unexpected BadRequest: %+v", bad)
	}
}
