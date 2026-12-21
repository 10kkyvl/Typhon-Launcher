package account

import "errors"

var ErrUnauthorized = errors.New(CodeUnauthenticated)

const (
	CodeUnauthenticated   = "unauthenticated"
	CodeInvalidLogin      = "invalid_credentials"
	CodeUsernameTaken     = "username_taken"
	CodeEmailTaken        = "email_taken"
	CodeInvalidEmail      = "invalid_email"
	CodeInvalidPassword   = "invalid_password"
	CodeInvalidUsername   = "invalid_username"
	CodeInvalidDisplay    = "invalid_display_name"
	CodeEmailImmutable    = "email_immutable"
	CodeNoChanges         = "no_changes"
	CodeAvatarTooLarge    = "avatar_too_large"
	CodeUnsupportedAvatar = "unsupported_avatar"
	CodeInvalidAvatar     = "invalid_avatar"
	CodeCoverTooLarge     = "cover_too_large"
	CodeUnsupportedCover  = "unsupported_cover"
	CodeInvalidCover      = "invalid_cover"
	CodeFrameNotGranted   = "frame_not_granted"
	CodeRateLimited       = "rate_limited"
	CodeBadRequest        = "bad_request"
	CodeBlocked           = "request_blocked"
	CodeInternal          = "internal"
	CodeNetwork           = "network_error"
	CodeServer            = "server_error"
	CodeVaultError        = "credential_store_error"
	CodeOutdated          = "launcher_outdated"
	CodeTermsRequired     = "terms_required"
	// CodeDiscordUnavailable: the backend does not serve the Discord routes
	// (yet), so a 404 there is a missing feature, not a missing record.
	CodeDiscordUnavailable = "discord_unavailable"
)

type Error struct {
	Code    string
	Field   string
	Status  int
	Message string
	cause   error
}

func (e *Error) Error() string {
	return e.Code
}

func (e *Error) Is(target error) bool {
	return target == ErrUnauthorized && e.Code == CodeUnauthenticated
}

func (e *Error) Unwrap() error {
	return e.cause
}
