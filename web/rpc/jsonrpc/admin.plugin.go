package jsonrpc

import (
	"context"
	"errors"
	"strings"

	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/Aone2233/nekomari/pkg/rpc"
)

func init() {
	RegisterWithGroupAndMeta("listPlugins", rpc.RoleAdmin, adminListPlugins, &rpc.MethodMeta{
		Name:    "admin:listPlugins",
		Summary: "List installed plugins with enabled/running state",
		Returns: "Plugin[]",
	})
	// Enabling a plugin is how an operator agrees to the capabilities it declares, and
	// `allowSystemRPC` in that list lets the plugin call admin RPCs with admin
	// authority — including `admin:dbExec` and `admin:exec`, which the HTTP path
	// guards with a second factor. Without this mark the gate had a two-request
	// bypass: a session cookie alone could enable such a plugin and let it run the
	// same statements `admin.dbquery.go` says a stolen session must not reach.
	//
	// Disabling goes through the same gate because the mark is per method. That is a
	// little more friction than a stop-the-bleeding switch deserves, and it is the
	// trade this file makes everywhere else: one gate, checked in one place.
	rpc.MarkSensitive("admin:setPluginEnabled")
	RegisterWithGroupAndMeta("setPluginEnabled", rpc.RoleAdmin, adminSetPluginEnabled, &rpc.MethodMeta{
		Name:    "admin:setPluginEnabled",
		Summary: "Enable or disable a plugin by short name",
		Returns: "null | { requires_approval: true }",
	})
	RegisterWithGroupAndMeta("getPluginLogs", rpc.RoleAdmin, adminGetPluginLogs, &rpc.MethodMeta{
		Name:    "admin:getPluginLogs",
		Summary: "Get the bounded runtime log buffer of a plugin",
		Returns: "{ logs: string }",
	})
	RegisterWithGroupAndMeta("deletePlugin", rpc.RoleAdmin, adminDeletePlugin, &rpc.MethodMeta{
		Name:    "admin:deletePlugin",
		Summary: "Delete an installed plugin and its persisted state",
		Returns: "null",
	})
	RegisterWithGroupAndMeta("getPluginConfiguration", rpc.RoleAdmin, adminGetPluginConfiguration, &rpc.MethodMeta{
		Name:    "admin:getPluginConfiguration",
		Summary: "Get a plugin's declared config items and saved values",
		Returns: "{ configuration: object, data: object, run_html: boolean }",
	})
	RegisterWithGroupAndMeta("setPluginConfiguration", rpc.RoleAdmin, adminSetPluginConfiguration, &rpc.MethodMeta{
		Name:    "admin:setPluginConfiguration",
		Summary: "Save a plugin's configuration values",
		Returns: "null",
	})
}

func adminListPlugins(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	return plugin.List(), nil
}

// adminSetPluginEnabled is the single switch entry point. When a plugin's
// declared permissions differ from the approved hash, or nobody approved its
// pages yet, enabling it returns { requires_approval: true } instead of an
// error; the caller then shows a permission dialog and retries with
// approved=true.
func adminSetPluginEnabled(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	short, ok := rpc.GetParamAs[string](req, "short")
	if !ok || strings.TrimSpace(short) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "short is required", nil)
	}
	enabled, _ := rpc.GetParamAs[bool](req, "enabled")
	approved, _ := rpc.GetParamAs[bool](req, "approved")
	if _, err := plugin.Manifest(short); enabled && err != nil {
		return nil, rpc.MakeError(rpc.NotFound, err.Error(), nil)
	}
	err := plugin.SetEnabled(short, enabled, approved)
	if errors.Is(err, plugin.ErrPermissionApprovalRequired) {
		return map[string]any{"requires_approval": true}, nil
	}
	if errors.Is(err, plugin.ErrNotInstalled) {
		return nil, rpc.MakeError(rpc.NotFound, err.Error(), nil)
	}
	// A plugin declares capabilities the panel grants it, and `allowSystemRPC` lets
	// it call admin RPCs with admin authority. Turning one on is therefore closer to
	// installing a user than to flipping a display option, and `approved` says the
	// operator was shown the permission list it is agreeing to.
	message := "disable plugin:" + short
	if enabled {
		message = "enable plugin:" + short
		if approved {
			message += " (approved declared permissions)"
		}
	}
	// A failed enable is recorded as well: the plugin's code ran before it failed.
	if err != nil {
		message += " (failed)"
	}
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, message, "warn")
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return nil, nil
}

func adminGetPluginLogs(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	short, ok := rpc.GetParamAs[string](req, "short")
	if !ok || strings.TrimSpace(short) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "short is required", nil)
	}
	return map[string]any{"logs": plugin.GetLogs(short)}, nil
}

func adminDeletePlugin(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	short, ok := rpc.GetParamAs[string](req, "short")
	if !ok || strings.TrimSpace(short) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "short is required", nil)
	}
	err := plugin.Delete(short)
	if errors.Is(err, plugin.ErrNotInstalled) {
		return nil, rpc.MakeError(rpc.NotFound, err.Error(), nil)
	}
	message := "delete plugin:" + short
	if err != nil {
		message += " (failed)" // what was deleted until then is gone
	}
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, message, "warn")
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return nil, nil
}

func adminGetPluginConfiguration(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	short, ok := rpc.GetParamAs[string](req, "short")
	if !ok || strings.TrimSpace(short) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "short is required", nil)
	}
	info, err := plugin.Manifest(short)
	if err != nil {
		return nil, rpc.MakeError(rpc.NotFound, err.Error(), nil)
	}
	values, err := plugin.GetConfiguration(short)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return map[string]any{"configuration": info.Configuration, "data": values, "run_html": plugin.PagesMayRun(short)}, nil
}

func adminSetPluginConfiguration(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	short, ok := rpc.GetParamAs[string](req, "short")
	if !ok || strings.TrimSpace(short) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "short is required", nil)
	}
	if _, err := plugin.Manifest(short); err != nil {
		return nil, rpc.MakeError(rpc.NotFound, err.Error(), nil)
	}
	data, _ := rpc.GetParamAs[map[string]any](req, "data")
	if err := plugin.SaveConfiguration(short, data); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, "set plugin configuration:"+short, "warn")
	if err := plugin.Reload(ctx, short); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "plugin configuration saved but reload failed: "+err.Error(), nil)
	}
	return nil, nil
}
