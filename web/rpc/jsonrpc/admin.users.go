package jsonrpc

import (
	"context"
	"errors"
	"fmt"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"gorm.io/gorm"
)

// admin.users.go
//
// Account management for the three tiers. Everything here is admin-only by
// omission from admin.tiers.go, which is deliberate: an operator who could mint
// accounts could mint an admin account, so the privilege stays where it is.
//
// Two invariants are enforced here rather than in the UI, because the UI is the
// part that can be bypassed with curl:
//
//   - the last admin cannot be deleted or demoted, or the panel has no owner;
//   - a demotion drops the account's sessions, so a stale cookie cannot keep
//     admin power after the role changed.

func init() {
	RegisterWithGroupAndMeta("listUsers", rpc.RoleAdmin, adminListUsers, &rpc.MethodMeta{
		Name:    "admin:listUsers",
		Summary: "List accounts and their roles",
		Returns: "{ users: {uuid, username, role, sso_type, created_at}[] }",
	})
	RegisterWithGroupAndMeta("createUser", rpc.RoleAdmin, adminCreateUser, &rpc.MethodMeta{
		Name:    "admin:createUser",
		Summary: "Create an account at an explicit role",
		Params: []rpc.ParamMeta{
			{Name: "username", Type: "string", Required: true},
			{Name: "password", Type: "string", Required: true},
			{Name: "role", Type: "string", Required: true, Description: "viewer|operator|admin"},
			{Name: "2fa_code", Type: "string", Required: false, Description: "One-time password; required when the account has 2FA enabled"},
		},
	})
	// An account outlives the session that created it. A stolen cookie, or the script of a
	// plugin page, must not be enough to leave an administrator behind, neither a new one
	// nor one made of an account that exists.
	rpc.MarkSensitive("admin:createUser")
	rpc.MarkSensitive("admin:setUserRole")
	RegisterWithGroupAndMeta("setUserRole", rpc.RoleAdmin, adminSetUserRole, &rpc.MethodMeta{
		Name:    "admin:setUserRole",
		Summary: "Change an account's role; a demotion ends its sessions",
		Params: []rpc.ParamMeta{
			{Name: "uuid", Type: "string", Required: true},
			{Name: "role", Type: "string", Required: true, Description: "viewer|operator|admin"},
			{Name: "2fa_code", Type: "string", Required: false, Description: "One-time password; required when the account has 2FA enabled"},
		},
		Returns: "{ previous: string, role: string }",
	})
	RegisterWithGroupAndMeta("deleteUser", rpc.RoleAdmin, adminDeleteUser, &rpc.MethodMeta{
		Name:    "admin:deleteUser",
		Summary: "Delete an account; the last admin cannot be deleted",
		Params: []rpc.ParamMeta{
			{Name: "uuid", Type: "string", Required: true, Description: "Account UUID"},
		},
	})
}

func adminListUsers(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	users, err := accounts.ListUsers()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to list accounts: "+err.Error(), nil)
	}
	return map[string]any{"users": users}, nil
}

func adminCreateUser(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if params.Username == "" || params.Password == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "username and password are required", nil)
	}
	user, err := accounts.CreateAccountWithRole(params.Username, params.Password, params.Role)
	if err != nil {
		// A refusal is worth a line: repeated refusals are a signal (someone
		// probing names, or a runaway client at the account ceiling), and the
		// panel already audits a rejected 2FA re-enrollment for the same reason.
		// The name is included but the password never is.
		auditUserChange(ctx, "create account %q refused: %v", params.Username, err)
		return nil, rpc.MakeError(rpc.InvalidParams, "Failed to create account: "+err.Error(), nil)
	}
	auditUserChange(ctx, "create account %q (%s)", user.Username, user.Role)
	return map[string]any{"uuid": user.UUID, "username": user.Username, "role": user.Role}, nil
}

func adminSetUserRole(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID string `json:"uuid"`
		Role string `json:"role"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if params.UUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "uuid is required", nil)
	}
	// The last-admin rule is enforced inside SetUserRole's transaction, so it
	// cannot race another demotion. This only translates the refusal.
	previous, err := accounts.SetUserRole(params.UUID, params.Role)
	if err != nil {
		auditUserChange(ctx, "set role on %s to %s refused: %v", params.UUID, params.Role, err)
		return nil, roleError("Failed to set role: ", err)
	}
	// A role change is the most privilege-relevant action in this file; the
	// panel's other credential operations (API keys, agent updates) are audited
	// and this one must not be the exception.
	auditUserChange(ctx, "set role %s -> %s on %s", previous, params.Role, params.UUID)
	return map[string]any{"previous": previous, "role": params.Role}, nil
}

func adminDeleteUser(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID string `json:"uuid"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if params.UUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "uuid is required", nil)
	}
	// Deleting the acting account signs the operator out of the panel they are
	// standing in, and on a single-admin install the data layer's last-admin rule
	// would refuse it anyway. Refuse here with a message that says what to do
	// instead, rather than relying on the operator to notice the "you" badge.
	if meta := rpc.MetaFromContext(ctx); meta != nil && meta.UserUUID == params.UUID {
		return nil, rpc.MakeError(rpc.InvalidParams,
			"You cannot delete the account you are signed in as; sign in as another admin first", nil)
	}
	if err := accounts.DeleteAccountByUUID(params.UUID); err != nil {
		auditUserChange(ctx, "delete account %s refused: %v", params.UUID, err)
		return nil, roleError("Failed to delete account: ", err)
	}
	auditUserChange(ctx, "delete account %s", params.UUID)
	return map[string]any{"deleted": params.UUID}, nil
}

// auditUserChange records an account mutation with the acting identity. Written
// as one helper so no future account method can forget the audit line.
func auditUserChange(ctx context.Context, format string, args ...any) {
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, "user: "+fmt.Sprintf(format, args...), "warn")
}

// roleError maps a data-layer refusal onto the RPC error a caller can act on.
// "Last admin" is a user error (promote someone first), not a server fault.
func roleError(prefix string, err error) *rpc.JsonRpcError {
	if errors.Is(err, accounts.ErrLastAdmin) {
		return rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return rpc.MakeError(rpc.InvalidParams, "Account not found", nil)
	}
	return rpc.MakeError(rpc.InvalidParams, prefix+err.Error(), nil)
}
