// Package mcp exposes the panel's RPC registry to Model Context Protocol clients.
//
// Why a thin bridge and not a second API: every tool here ends in jsonrpc.Dispatch, the same gate
// /api/rpc2 uses -- private-site check, rpc.CheckPrincipal, then the query budget. An MCP client
// therefore holds exactly the permissions of the principal that authenticated the request, and a
// method added to the registry becomes callable without a second definition to drift from.
//
// The shape is borrowed from komari-monitor/komari's web/mcp (search + describe + one generic
// call, with input schemas derived from the method metadata that already exists); the
// implementation is not. Theirs also exposes a terminal tool, which is a policy decision this
// package deliberately leaves out: exec and terminal already have their own step-up gate, and a
// new entry point to a shell is not something to add as a side effect of adding a protocol.
//
// Off unless explicitly enabled (NEKOMARI_MCP=1). A new network surface must not appear on an
// existing panel because it shipped in an upgrade; an operator turns it on and reads what it is.
package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/utils"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/rpc/jsonrpc"
	"github.com/gin-gonic/gin"
)

const (
	// protocolVersion is the MCP revision this server speaks. An initialize request that names a
	// different one still gets this answer, which is what the specification asks for: the server
	// states what it supports and the client decides whether to continue.
	protocolVersion = "2025-06-18"
	enabledEnv      = "NEKOMARI_MCP"
	maxRequestBody  = 1 << 20
)

func enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(enabledEnv))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// JSON-RPC 2.0 error codes. Named here rather than reused from pkg/rpc because these belong to the
// MCP exchange, not to the panel's method errors that travel inside a tool result.
const (
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type errorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *errorBody      `json:"error,omitempty"`
}

// Handle answers one MCP message over HTTP. Authentication and the principal are the ones the
// identity middleware already resolved for this request -- nothing here reads a credential.
func Handle(c *gin.Context) {
	if !enabled() {
		c.Status(http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBody))
	if err != nil {
		writeError(c, nil, codeInvalidRequest, "request body too large or unreadable")
		return
	}
	var msg request
	if err := json.Unmarshal(body, &msg); err != nil {
		writeError(c, nil, codeInvalidRequest, "invalid JSON")
		return
	}
	if msg.JSONRPC != "" && msg.JSONRPC != "2.0" {
		writeError(c, msg.ID, codeInvalidRequest, "jsonrpc must be 2.0")
		return
	}

	principal := api.GetPrincipal(c)
	if principal == nil {
		principal = rpc.NewAnonymousPrincipal()
	}

	switch msg.Method {
	case "initialize":
		writeResult(c, msg.ID, map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "Nekomari", "version": utils.CurrentVersion},
			"instructions":    instructions(principal),
		})
	case "notifications/initialized", "notifications/cancelled":
		// Notifications carry no id and expect no body.
		c.Status(http.StatusAccepted)
	case "ping":
		writeResult(c, msg.ID, map[string]any{})
	case "tools/list":
		writeResult(c, msg.ID, map[string]any{"tools": toolsFor(principal)})
	case "tools/call":
		result, err := callTool(c, principal, msg.Params)
		if err != nil {
			writeError(c, msg.ID, err.code, err.message)
			return
		}
		writeResult(c, msg.ID, result)
	default:
		writeError(c, msg.ID, codeMethodNotFound, "method not found: "+msg.Method)
	}
}

func instructions(p *rpc.Principal) string {
	return "This server bridges to the Nekomari panel's RPC registry. Call rpc_search to discover " +
		"methods this caller may use, rpc_describe for one method's parameters, and rpc_call to run " +
		"one. Permissions are the caller's own: a method outside this principal's role and scopes " +
		"answers permission denied, exactly as it would over /api/rpc2. Principal: " + p.PrimaryRole() + "."
}

func writeResult(c *gin.Context, id json.RawMessage, result any) {
	c.JSON(http.StatusOK, response{JSONRPC: "2.0", ID: id, Result: result})
}

func writeError(c *gin.Context, id json.RawMessage, code int, message string) {
	c.JSON(http.StatusOK, response{JSONRPC: "2.0", ID: id, Error: &errorBody{Code: code, Message: message}})
}

type toolError struct {
	code    int
	message string
}

// callTool runs one tool. The permission check happens twice on purpose: once here so the caller
// gets a clear MCP error instead of a result body that looks like data, and once inside
// jsonrpc.Dispatch, which is the gate that actually owns the decision.
func callTool(c *gin.Context, p *rpc.Principal, raw json.RawMessage) (any, *toolError) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &toolError{codeInvalidParams, "invalid tools/call params"}
		}
	}
	switch params.Name {
	case "rpc_search":
		query, _ := params.Arguments["query"].(string)
		return textResult(searchMethods(p, query)), nil
	case "rpc_describe":
		method, _ := params.Arguments["method"].(string)
		if method == "" {
			return nil, &toolError{codeInvalidParams, "method is required"}
		}
		described, err := describeMethod(p, method)
		if err != nil {
			return nil, err
		}
		return textResult(described), nil
	case "rpc_call":
		method, _ := params.Arguments["method"].(string)
		if method == "" {
			return nil, &toolError{codeInvalidParams, "method is required"}
		}
		if !rpc.CheckPrincipal(p, method) {
			return errorResult("permission denied: " + method), nil
		}
		meta := &rpc.ContextMeta{Principal: p, Permission: p.PrimaryRole()}
		req := &rpc.JsonRpcRequest{Version: rpc.RPC_VERSION, Method: method, Params: params.Arguments["params"]}
		out := jsonrpc.Dispatch(c.Request.Context(), meta, req)
		if out == nil {
			return nil, &toolError{codeInternal, "no response from dispatch"}
		}
		if out.Error != nil {
			return errorResult(out.Error.Message), nil
		}
		return textResult(out.Result), nil
	default:
		return nil, &toolError{codeInvalidParams, "unknown tool: " + params.Name}
	}
}

func textResult(value any) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": encode(value)}}, "isError": false}
}

func errorResult(message string) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": message}}, "isError": true}
}

func encode(value any) string {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}
