package biz

// Failure identifies an application failure independently of the transport.
// Its text is the error code clients receive.
type Failure string

func (f Failure) Error() string { return string(f) }

// The failures the business and data layers report. internal/server maps
// each to a response status; any other error is an internal error.
const (
	// NotFound reports that the addressed resource does not exist.
	NotFound Failure = "NOT_FOUND"
	// Unauthenticated rejects a request without a valid access token.
	Unauthenticated Failure = "AUTH_UNAUTHENTICATED"
	// Forbidden rejects a request the caller may not make.
	Forbidden Failure = "AUTH_FORBIDDEN"
	// InvalidCredentials rejects a sign-in with an unknown email or wrong password.
	InvalidCredentials Failure = "AUTH_INVALID_CREDENTIALS"
	// EmailNotVerified rejects a sign-in before the account proved its email
	// address, when verification is required.
	EmailNotVerified Failure = "AUTH_EMAIL_NOT_VERIFIED"
	// InvalidRefresh rejects a refresh token that cannot be rotated.
	InvalidRefresh Failure = "AUTH_INVALID_REFRESH_TOKEN"
	// InvalidToken rejects unknown, expired and already used single-use tokens.
	InvalidToken Failure = "AUTH_INVALID_TOKEN"
	// InvalidCurrentPassword rejects a password change whose current password is wrong.
	InvalidCurrentPassword Failure = "AUTH_INVALID_CURRENT_PASSWORD"
	// EmailTaken rejects an email address another account uses.
	EmailTaken Failure = "USER_EMAIL_TAKEN"
	// CannotDeleteSelf stops administrators from deleting their own account.
	CannotDeleteSelf Failure = "USER_CANNOT_DELETE_SELF"
	// UnknownRole rejects a role assignment naming a role that does not exist.
	UnknownRole Failure = "UNKNOWN_ROLE"
	// RoleNameTaken rejects a role name another role uses.
	RoleNameTaken Failure = "ROLE_NAME_TAKEN"
	// RoleProtected stops renaming or deleting a system role.
	RoleProtected Failure = "ROLE_PROTECTED"
	// UnknownPermission rejects a grant outside the permission catalog.
	UnknownPermission Failure = "UNKNOWN_PERMISSION"
	// RateLimited rejects a request over its throttle limit.
	RateLimited Failure = "RATE_LIMITED"
	// Unavailable reports that a dependency the operation needs is down.
	Unavailable Failure = "SERVICE_UNAVAILABLE"
)
