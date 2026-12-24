package errors

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
)

const (
	Domain = "arcanechat.v1"

	ReasonValidationFailed   = "VALIDATION_FAILED"
	ReasonInvalidEmail       = "INVALID_EMAIL"
	ReasonInvalidChatName    = "INVALID_CHAT_NAME"
	ReasonInvalidChatMembers = "INVALID_CHAT_MEMBERS"
	ReasonInvalidVoiceObject = "INVALID_VOICE_OBJECT"
	ReasonAuthRequired       = "AUTH_REQUIRED"
	ReasonInvalidToken       = "INVALID_TOKEN"
	ReasonInvalidCredentials = "INVALID_CREDENTIALS"
	ReasonForbiddenUserScope = "FORBIDDEN_USER_SCOPE"
	ReasonUserNotFound       = "USER_NOT_FOUND"
	ReasonUsersNotFound      = "USERS_NOT_FOUND"
	ReasonUserAlreadyExists  = "USER_ALREADY_EXISTS"
	ReasonChatAccessDenied   = "CHAT_ACCESS_DENIED"
	ReasonChatMemberExists   = "CHAT_MEMBER_EXISTS"
	ReasonRequestCanceled    = "REQUEST_CANCELED"
	ReasonRequestTimeout     = "REQUEST_TIMEOUT"
	ReasonInternal           = "INTERNAL_ERROR"
)

type grpcStatusError interface {
	error
	GRPCStatus() *status.Status
}

type fieldRule struct {
	field       string
	reason      string
	description string
}

type domainMapping struct {
	target  error
	code    codes.Code
	reason  string
	message string
	field   *fieldRule
}

var domainMappings = []domainMapping{
	{
		target:  context.Canceled,
		code:    codes.Canceled,
		reason:  ReasonRequestCanceled,
		message: "request canceled",
	},
	{
		target:  context.DeadlineExceeded,
		code:    codes.DeadlineExceeded,
		reason:  ReasonRequestTimeout,
		message: "request timeout",
	},
	{
		target:  domainUser.ErrDoesNotExist,
		code:    codes.NotFound,
		reason:  ReasonUserNotFound,
		message: "user not found",
	},
	{
		target:  domainUser.ErrAlreadyExists,
		code:    codes.AlreadyExists,
		reason:  ReasonUserAlreadyExists,
		message: "user already exists",
	},
	{
		target:  domainUser.ErrNotAllExist,
		code:    codes.NotFound,
		reason:  ReasonUsersNotFound,
		message: "some users do not exist",
	},
	{
		target:  domainUser.ErrInvalidEmailFormat,
		code:    codes.InvalidArgument,
		reason:  ReasonInvalidEmail,
		message: "invalid email address",
		field: &fieldRule{
			field:       "email",
			reason:      "string.email",
			description: "must be a valid email address",
		},
	},
	{
		target:  domainUser.ErrInvalidEmailLength,
		code:    codes.InvalidArgument,
		reason:  ReasonInvalidEmail,
		message: "invalid email address",
		field: &fieldRule{
			field:       "email",
			reason:      "string.max_len",
			description: "must be between 1 and 255 characters",
		},
	},
	{
		target:  domainUser.ErrInvalidCredentials,
		code:    codes.Unauthenticated,
		reason:  ReasonInvalidCredentials,
		message: "invalid credentials",
	},
	{
		target:  bcrypt.ErrMismatchedHashAndPassword,
		code:    codes.Unauthenticated,
		reason:  ReasonInvalidCredentials,
		message: "invalid credentials",
	},
	{
		target:  domainChat.ErrAccessDenied,
		code:    codes.PermissionDenied,
		reason:  ReasonChatAccessDenied,
		message: "chat access denied",
	},
	{
		target:  domainChat.ErrMemberExists,
		code:    codes.AlreadyExists,
		reason:  ReasonChatMemberExists,
		message: "user is already a chat member",
	},
	{
		target:  domainChat.ErrShortName,
		code:    codes.InvalidArgument,
		reason:  ReasonInvalidChatName,
		message: "chat name is required",
		field: &fieldRule{
			field:       "name",
			reason:      "string.min_len",
			description: "chat name is required",
		},
	},
	{
		target:  domainChat.ErrInvalidMembersLen,
		code:    codes.InvalidArgument,
		reason:  ReasonInvalidChatMembers,
		message: "chat requires at least one other member",
		field: &fieldRule{
			field:       "member_ids",
			reason:      "repeated.min_items",
			description: "chat requires at least one other member",
		},
	},
	{
		target:  domainMessage.ErrInvalidVoiceObject,
		code:    codes.InvalidArgument,
		reason:  ReasonInvalidVoiceObject,
		message: "invalid voice object key",
		field: &fieldRule{
			field:       "object_key",
			reason:      "object_key.chat_scope",
			description: "must be an object key issued for this chat",
		},
	},
}

func New(code codes.Code, reason, message string) error {
	base := status.New(code, message)
	withDetails, err := base.WithDetails(&errdetails.ErrorInfo{
		Reason: reason,
		Domain: Domain,
	})
	if err != nil {
		return base.Err()
	}

	return withDetails.Err()
}

func BadRequest(reason, message string, violations []*errdetails.BadRequest_FieldViolation) error {
	base := status.New(codes.InvalidArgument, message)
	withDetails, err := base.WithDetails(
		&errdetails.ErrorInfo{
			Reason: reason,
			Domain: Domain,
		},
		&errdetails.BadRequest{
			FieldViolations: violations,
		},
	)
	if err != nil {
		return base.Err()
	}

	return withDetails.Err()
}

func MapError(err error) error {
	if err == nil {
		return nil
	}

	if gs, ok := errors.AsType[grpcStatusError](err); ok {
		if s := gs.GRPCStatus(); s != nil {
			return s.Err()
		}
	}

	if validationErr, ok := errors.AsType[*validate.Error](err); ok {
		return validationStatus(validationErr)
	}

	for _, m := range domainMappings {
		if !errors.Is(err, m.target) {
			continue
		}
		if m.field != nil {
			return BadRequest(m.reason, m.message, []*errdetails.BadRequest_FieldViolation{{
				Field:       m.field.field,
				Reason:      m.field.reason,
				Description: m.field.description,
			}})
		}

		return New(m.code, m.reason, m.message)
	}

	return New(codes.Internal, ReasonInternal, "internal error")
}

func validationStatus(validationErr *validate.Error) error {
	fieldViolations := make([]*errdetails.BadRequest_FieldViolation, 0, len(validationErr.Violations))
	for _, violation := range validationErr.Violations {
		fieldViolations = append(fieldViolations, &errdetails.BadRequest_FieldViolation{
			Field:       violation.Field,
			Description: violation.Message,
			Reason:      violation.Rule,
		})
	}

	return BadRequest(ReasonValidationFailed, formatValidationMessage(validationErr.Violations), fieldViolations)
}

func formatValidationMessage(violations []validate.FieldViolation) string {
	if len(violations) == 0 {
		return "invalid request"
	}

	var b strings.Builder
	for i, v := range violations {
		if i > 0 {
			b.WriteString("; ")
		}

		msg := v.Message
		if msg == "" {
			msg = "invalid value"
		}

		if v.Field != "" {
			b.WriteString(v.Field)
			b.WriteString(": ")
		}
		b.WriteString(msg)
	}

	return b.String()
}
