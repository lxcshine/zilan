package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// UserService defines the user service interface
type UserService interface {
	// Register creates a new user account
	Register(ctx context.Context, req *types.RegisterRequest) (*types.User, error)
	// Login authenticates a user and returns tokens
	Login(ctx context.Context, req *types.LoginRequest) (*types.LoginResponse, error)
	// GetOIDCAuthorizationURL builds the third-party OIDC authorization URL
	GetOIDCAuthorizationURL(ctx context.Context, redirectURI string) (*types.OIDCAuthURLResponse, error)
	// LoginWithOIDC exchanges the callback code, auto-provisions users if needed, and completes login.
	// provisioning is the default tenant mode for a newly auto-created user
	// (resolved by the caller from auth.default_tenant_mode).
	LoginWithOIDC(ctx context.Context, code, redirectURI string, provisioning types.TenantProvisioningMode) (*types.OIDCCallbackResponse, error)
	// GetUserByID gets a user by ID
	GetUserByID(ctx context.Context, id string) (*types.User, error)
	// GetUsersByIDs batch-fetches users by id, returning a map keyed by
	// user id. Missing ids are simply absent from the result; the call
	// is not an error when some ids resolve to no row. Used on hot list
	// endpoints (tenant members, audit logs) to avoid N+1 queries.
	GetUsersByIDs(ctx context.Context, ids []string) (map[string]*types.User, error)
	// GetUserByEmail gets a user by email
	GetUserByEmail(ctx context.Context, email string) (*types.User, error)
	// GetUserByUsername gets a user by username
	GetUserByUsername(ctx context.Context, username string) (*types.User, error)
	// GetUserByTenantID gets the first user (owner) of a tenant
	GetUserByTenantID(ctx context.Context, tenantID uint64) (*types.User, error)
	// UpdateUser updates user information
	UpdateUser(ctx context.Context, user *types.User) error
	// DeleteUser deletes a user
	DeleteUser(ctx context.Context, id string) error
	// ChangePassword changes user password
	ChangePassword(ctx context.Context, userID string, oldPassword, newPassword string) error
	// AdminResetPassword replaces a user's password without requiring the old
	// password and revokes all of that user's existing sessions. Callers must
	// enforce the system-admin and cannot-reset-self guards before invoking it.
	AdminResetPassword(ctx context.Context, userID string, newPassword string) error
	// ValidatePassword validates user password
	ValidatePassword(ctx context.Context, userID string, password string) error
	// GenerateTokens generates access and refresh tokens for user
	GenerateTokens(ctx context.Context, user *types.User) (accessToken, refreshToken string, err error)
	// BuildLoginMemberships projects the user's tenant memberships into
	// the login-response shape. activeTenant is reused (without an extra
	// lookup) for the matching row's TenantName. The slice is guaranteed
	// non-nil so callers can serialise it as an empty JSON array when the
	// membership table is unavailable.
	BuildLoginMemberships(ctx context.Context, user *types.User, activeTenant *types.Tenant) []types.Membership
	// SwitchTenant issues a new token pair scoped to targetTenantID and
	// returns the corresponding LoginResponse. The caller's previous
	// refresh token (passed in for revocation) is invalidated. Membership
	// is verified via the TenantMember service before tokens are issued.
	SwitchTenant(ctx context.Context, user *types.User, targetTenantID uint64, currentRefreshToken string) (*types.LoginResponse, error)
	// ValidateToken validates an access token. It returns the user
	// referenced by the token plus the active tenant ID encoded in the
	// JWT's `tenant_id` claim — the latter lets the auth middleware
	// honour /auth/switch-tenant sessions that were minted with a
	// non-home tenant. Falls back to user.TenantID when the claim is
	// missing (old tokens issued before tenant-level RBAC).
	ValidateToken(ctx context.Context, token string) (*types.User, uint64, error)
	// RefreshToken refreshes access token using refresh token
	RefreshToken(ctx context.Context, refreshToken string) (accessToken, newRefreshToken string, err error)
	// RevokeToken revokes a token
	RevokeToken(ctx context.Context, token string) error
	// Logout revokes every outstanding access/refresh token for the user
	// identified by the presented JWT.
	Logout(ctx context.Context, token string) error
	// GetCurrentUser gets current user from context
	GetCurrentUser(ctx context.Context) (*types.User, error)
	// SearchUsers searches users by username or email
	SearchUsers(ctx context.Context, query string, limit int) ([]*types.User, error)
	// ListSystemAdmins lists users with IsSystemAdmin=true.
	// Returns the page of admins plus the total count (for pagination UI);
	// callers pass offset/limit to page through results. Used by the
	// /api/v1/system/admin/list endpoint, gated to SystemAdmin callers.
	ListSystemAdmins(ctx context.Context, offset, limit int) ([]*types.User, int64, error)
	// RevokeSystemAdmin removes system-admin privileges with the
	// last-admin/self-revoke checks performed atomically.
	RevokeSystemAdmin(ctx context.Context, userID, actorID string) (*types.User, error)
	// UpdateUserPreferences partially updates the calling user's
	// preferences blob (PATCH semantics: only keys present in `patch`
	// overwrite existing values). Returns the updated, persisted prefs.
	UpdateUserPreferences(ctx context.Context, userID string, patch types.UserPreferences) (types.UserPreferences, error)
	// ListAllUsersForAdmin 列出全部用户（含系统管理员标记与文件能力开关），
	// 返回分页数据 + 总数 + 普通用户数，供「用户管理」页面使用。
	// keyword 为空则不过滤；仅 SystemAdmin 调用方可达。
	ListAllUsersForAdmin(ctx context.Context, keyword string, offset, limit int) ([]*types.User, int64, int64, error)
	// DeleteUserByAdmin 由系统管理员删除普通用户。拒绝删除系统管理员与自己，
	// 并清理该用户的登录令牌，避免残留会话继续可用。
	DeleteUserByAdmin(ctx context.Context, userID, actorID string) error
	// SetUserFileCapabilities 设置普通用户的上传/删除文件能力。
	// 对系统管理员调用返回错误（管理员不受此限制，避免自锁）。
	SetUserFileCapabilities(ctx context.Context, userID string, canUpload, canDelete bool) (*types.User, error)
}

// UserRepository defines the user repository interface
type UserRepository interface {
	// CreateUser creates a user
	CreateUser(ctx context.Context, user *types.User) error
	// GetUserByID gets a user by ID
	GetUserByID(ctx context.Context, id string) (*types.User, error)
	// GetUsersByIDs batch-fetches users by id, returning a map keyed by
	// user id. Missing ids are simply absent from the result.
	GetUsersByIDs(ctx context.Context, ids []string) (map[string]*types.User, error)
	// GetUserByEmail gets a user by email
	GetUserByEmail(ctx context.Context, email string) (*types.User, error)
	// GetUserByUsername gets a user by username
	GetUserByUsername(ctx context.Context, username string) (*types.User, error)
	// GetUserByPhone gets a user by mobile number (P0-4 dual-channel login).
	// Returns ErrUserNotFound when no user has that phone.
	GetUserByPhone(ctx context.Context, phone string) (*types.User, error)
	// GetUserByTenantID gets the first user (owner) of a tenant
	GetUserByTenantID(ctx context.Context, tenantID uint64) (*types.User, error)
	// UpdateUser updates a user
	UpdateUser(ctx context.Context, user *types.User) error
	// DeleteUser deletes a user
	DeleteUser(ctx context.Context, id string) error
	// ListUsers lists users with pagination
	ListUsers(ctx context.Context, offset, limit int) ([]*types.User, error)
	// ListSystemAdmins lists users where is_system_admin = true.
	// Walks the partial-friendly idx_users_is_system_admin index. Returns
	// the slice plus the total count for pagination metadata. Used by
	// the system-admin management endpoint.
	ListSystemAdmins(ctx context.Context, offset, limit int) ([]*types.User, int64, error)
	// RevokeSystemAdmin removes system-admin privileges with the
	// last-admin/self-revoke checks performed atomically.
	RevokeSystemAdmin(ctx context.Context, userID, actorID string) (*types.User, error)
	// SearchUsers searches users by username or email
	SearchUsers(ctx context.Context, query string, limit int) ([]*types.User, error)
	// ListAllUsers 列出全部用户（含管理员），返回分页数据 + 总数 + 普通用户数。
	// keyword 非空时按用户名/邮箱模糊匹配。供系统管理员的「用户管理」使用。
	ListAllUsers(ctx context.Context, keyword string, offset, limit int) ([]*types.User, int64, int64, error)
	// UpdateUserFileCapabilities 只更新 can_upload / can_delete 两列，
	// 不触碰其它字段，避免与并发的资料更新互相覆盖。
	UpdateUserFileCapabilities(ctx context.Context, userID string, canUpload, canDelete bool) error
}

// AuthTokenRepository defines the auth token repository interface
type AuthTokenRepository interface {
	// CreateToken creates an auth token
	CreateToken(ctx context.Context, token *types.AuthToken) error
	// GetTokenByValue gets a token by its value
	GetTokenByValue(ctx context.Context, tokenValue string) (*types.AuthToken, error)
	// GetTokensByUserID gets all tokens for a user
	GetTokensByUserID(ctx context.Context, userID string) ([]*types.AuthToken, error)
	// UpdateToken updates a token
	UpdateToken(ctx context.Context, token *types.AuthToken) error
	// DeleteToken deletes a token
	DeleteToken(ctx context.Context, id string) error
	// DeleteExpiredTokens deletes all expired tokens
	DeleteExpiredTokens(ctx context.Context) error
	// RevokeTokensByUserID revokes all tokens for a user
	RevokeTokensByUserID(ctx context.Context, userID string) error
}
