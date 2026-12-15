# gRPC v1 contract

Dual-transport projects expose all 27 business operations from [HTTP v1](contract.md). Both transports share field constraints, role checks, throttling, sessions and business results. Browser documentation and operational HTTP endpoints are outside this mapping.

## Operation map

The installer targets the following service names. Method names below are proposed for the first Protobuf definitions. Paths omit `/api/v1`.

| HTTP operation | RPC |
| --- | --- |
| GET /auth/me | AuthService.GetProfile |
| PATCH /auth/me | AuthService.UpdateProfile |
| POST /auth/register | AuthService.Register |
| POST /auth/login | AuthService.Login |
| POST /auth/refresh | AuthService.Refresh |
| POST /auth/logout | AuthService.Logout |
| POST /auth/password/change | AuthService.ChangePassword |
| POST /auth/password/forgot | AuthService.ForgotPassword |
| POST /auth/password/reset | AuthService.ResetPassword |
| POST /auth/email/verify | AuthService.VerifyEmail |
| POST /auth/email/resend | AuthService.ResendVerification |
| GET /auth/sessions | SessionService.ListMySessions |
| DELETE /auth/sessions/:id | SessionService.RevokeMySession |
| DELETE /auth/sessions | SessionService.RevokeOtherSessions |
| GET /users/:id/sessions | SessionService.ListUserSessions |
| DELETE /users/:id/sessions/:sessionId | SessionService.RevokeUserSession |
| GET /users | UserService.ListUsers |
| GET /users/:id | UserService.GetUser |
| POST /users | UserService.CreateUser |
| PATCH /users/:id | UserService.UpdateUser |
| DELETE /users/:id | UserService.DeleteUser |
| GET /roles | RoleService.ListRoles |
| GET /roles/:id | RoleService.GetRole |
| POST /roles | RoleService.CreateRole |
| PATCH /roles/:id | RoleService.UpdateRole |
| DELETE /roles/:id | RoleService.DeleteRole |
| GET /permissions | PermissionService.ListPermissions |

## Messages and credentials

Use the corresponding HTTP path, query and body fields as request inputs. Preserve optional field presence on updates, including omitted versus empty role lists. Return named response messages. List responses wrap repeated items, paginated users include total, page and limit, and operations with no content return an empty message. HTTP adapters preserve bare arrays, nulls, UUID strings, pagination and status codes.

Use authorization metadata for bearer access tokens and message fields for refresh tokens. Native clients do not need browser cookies or CSRF headers. Sessions opened through one transport can be refreshed or revoked through the other.

## Errors

Return the same application error code and applicable field violations in structured details. Choose the status from the business failure, independently of HTTP encoding.

| Corresponding HTTP status | gRPC status |
| --- | --- |
| 400 | INVALID_ARGUMENT |
| 401 | UNAUTHENTICATED |
| 403 | PERMISSION_DENIED |
| 404 | NOT_FOUND |
| 409 | ALREADY_EXISTS for duplicate names or emails, FAILED_PRECONDITION for state conflicts |
| 429 | RESOURCE_EXHAUSTED |
| 500 | INTERNAL |
| 503 | UNAVAILABLE |
