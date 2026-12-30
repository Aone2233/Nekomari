package mcp

import (
	"sort"
	"strings"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

// toolsFor describes the three tools. There is no per-method tool: the registry has hundreds of
// methods whose parameters already carry metadata, and generating one tool each would be a second
// schema to keep in sync with the first. A client discovers what it may call instead.
func toolsFor(p *rpc.Principal) []map[string]any {
	return []map[string]any{
		{
			"name": "rpc_search",
			"description": "List the Nekomari RPC methods this caller is permitted to use, filtered by a " +
				"substring of the method name or summary. Call this before rpc_describe or rpc_call.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Substring to match; empty lists every permitted method"},
				},
			},
		},
		{
			"name":        "rpc_describe",
			"description": "Return one method's summary, description and parameter schema.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"method"},
				"properties": map[string]any{
					"method": map[string]any{"type": "string", "description": "Method name, e.g. common:getNodes"},
				},
			},
		},
		{
			"name": "rpc_call",
			"description": "Run one permitted RPC method and return its result. Permissions are the caller's " +
				"own; a method outside this principal's role and scopes answers permission denied. If a method " +
				"answers that a 2FA code is required, ask the user for a current one and repeat the call with " +
				"it as 2fa_code in params.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"method"},
				"properties": map[string]any{
					"method": map[string]any{"type": "string", "description": "Method name, e.g. common:getNodes"},
					"params": map[string]any{"type": "object", "description": "Object of parameters, as the method's schema describes them"},
				},
			},
		},
	}
}

type methodSummary struct {
	Method  string `json:"method"`
	Summary string `json:"summary,omitempty"`
}

type methodDetail struct {
	Method      string          `json:"method"`
	Summary     string          `json:"summary,omitempty"`
	Description string          `json:"description,omitempty"`
	Params      []rpc.ParamMeta `json:"params,omitempty"`
	Returns     string          `json:"returns,omitempty"`
	InputSchema map[string]any  `json:"inputSchema"`
}

// searchMethods answers with the methods this principal may actually call, so a client that follows
// the result never needs to discover a permission denial by trying. rpc.* internals are included
// when permitted: rpc.version and rpc.methods are useful, and hiding them would be a policy the
// permission table already states.
func searchMethods(p *rpc.Principal, query string) []methodSummary {
	query = strings.ToLower(strings.TrimSpace(query))
	found := make([]methodSummary, 0, 32)
	for _, method := range rpc.ListMethods() {
		if !rpc.CheckPrincipal(p, method) {
			continue
		}
		summary := ""
		if meta := rpc.MetaOf(method); meta != nil {
			summary = meta.Summary
		}
		if query != "" && !strings.Contains(strings.ToLower(method), query) &&
			!strings.Contains(strings.ToLower(summary), query) {
			continue
		}
		found = append(found, methodSummary{Method: method, Summary: summary})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Method < found[j].Method })
	return found
}

func describeMethod(p *rpc.Principal, method string) (*methodDetail, *toolError) {
	if !rpc.CheckPrincipal(p, method) {
		return nil, &toolError{codeInvalidParams, "permission denied: " + method}
	}
	if !registered(method) {
		return nil, &toolError{codeInvalidParams, "method not found: " + method}
	}
	meta := rpc.MetaOf(method)
	detail := &methodDetail{Method: method, InputSchema: map[string]any{"type": "object"}}
	if meta != nil {
		detail.Summary = meta.Summary
		detail.Description = meta.Description
		detail.Params = meta.Params
		detail.Returns = meta.Returns
		detail.InputSchema = buildInputSchema(meta)
	}
	return detail, nil
}

func registered(method string) bool {
	for _, name := range rpc.ListMethods() {
		if name == method {
			return true
		}
	}
	return false
}

// buildInputSchema turns the panel's own parameter metadata into the JSON Schema an MCP client
// validates against. Types the panel declares as alternatives ("string|number") become untyped
// strings with the original spelling in the description, because a schema that guesses one branch
// would reject the other.
func buildInputSchema(meta *rpc.MethodMeta) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for _, param := range meta.Params {
		if param.Name == "" {
			continue
		}
		entry := map[string]any{}
		switch declared := strings.TrimSpace(param.Type); {
		case declared == "":
			entry["type"] = "string"
		case strings.Contains(declared, "|"):
			entry["type"] = "string"
			entry["description"] = strings.TrimSpace(param.Description + " (declared as " + declared + ")")
		case declared == "string", declared == "number", declared == "integer", declared == "boolean", declared == "object", declared == "array":
			entry["type"] = declared
		default:
			entry["type"] = "string"
		}
		if param.Description != "" {
			if _, already := entry["description"]; !already {
				entry["description"] = param.Description
			}
		}
		properties[param.Name] = entry
		if param.Required {
			required = append(required, param.Name)
		}
	}
	schema := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}
