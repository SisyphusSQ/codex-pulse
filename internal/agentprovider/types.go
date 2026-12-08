// Package agentprovider defines the product-level client boundary. Model vendors
// such as OpenAI and Anthropic deliberately do not belong to this namespace.
package agentprovider

import (
	"errors"
	"strings"
)

const (
	Codex         = "codex"
	Cursor        = "cursor"
	Grok          = "grok"
	DSH           = "dsh"
	AGY           = "agy"
	OpenCode      = "opencode"
	OpenCodeLocal = "opencode_local"
)

var ErrInvalidProvider = errors.New("agent provider is invalid")

type Scope struct {
	Provider string `json:"provider"`
}

// Descriptor contains the local runtime capabilities shared by control and query paths.
type Descriptor struct {
	ID              string
	CanRefreshQuota bool
}

var descriptors = [...]Descriptor{
	{ID: Codex}, {ID: Cursor, CanRefreshQuota: true}, {ID: Grok, CanRefreshQuota: true},
	{ID: DSH}, {ID: AGY, CanRefreshQuota: true}, {ID: OpenCode},
}

// IDs returns the stable provider order used by discovery and global refresh.
func IDs() []string {
	ids := make([]string, len(descriptors))
	for i, spec := range descriptors {
		ids[i] = spec.ID
	}
	return ids
}

func Lookup(id string) (Descriptor, bool) {
	for _, spec := range descriptors {
		if spec.ID == id {
			return spec, true
		}
	}
	return Descriptor{}, false
}

func Normalize(value string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(value))
	if id == "" {
		return Codex, nil
	}
	if _, ok := Lookup(id); ok {
		return id, nil
	}
	return "", ErrInvalidProvider
}

type Coverage struct {
	Capability string `json:"capability"`
	State      string `json:"state"`
	Source     string `json:"source"`
	Reason     string `json:"reason"`
	ItemCount  *int64 `json:"itemCount"`
}

type Context struct {
	EffectiveProvider string     `json:"effectiveProvider"`
	Sources           []string   `json:"sources"`
	Capabilities      []string   `json:"capabilities"`
	Coverage          []Coverage `json:"coverage"`
}

func CodexContext() Context {
	return Context{
		EffectiveProvider: Codex,
		Sources:           []string{"codex_local_jsonl", "codex_app_server"},
		Capabilities: []string{
			"account", "quota", "sessions", "projects", "models", "tools", "tokens", "estimated_cost",
		},
		Coverage: []Coverage{
			{Capability: "sessions", State: "available", Source: "codex_local_jsonl", Reason: "structured_events"},
			{Capability: "tokens", State: "available", Source: "codex_local_jsonl", Reason: "usage_events"},
			{Capability: "quota", State: "available", Source: "codex_app_server", Reason: "provider_quota"},
		},
	}
}

func GrokContext() Context {
	return Context{
		EffectiveProvider: Grok,
		Sources:           []string{"grok.summary", "grok.updates", "grok.billing"},
		Capabilities: []string{
			"account", "quota", "sessions", "projects", "models", "tools", "tokens", "reported_cost", "estimated_cost",
		},
		Coverage: []Coverage{
			{Capability: "sessions", State: "available", Source: "grok.summary", Reason: "summary_json"},
			{Capability: "tokens", State: "available", Source: "grok.updates", Reason: "turn_completed_usage"},
			{Capability: "quota", State: "available", Source: "grok.billing", Reason: "cli_proxy_credits"},
		},
	}
}

// AGYContext 返回 Antigravity 客户端的基础数据源与能力声明；不包含 tools 调用统计。
func AGYContext() Context {
	return Context{
		EffectiveProvider: AGY,
		Sources: []string{
			"agy.conversation_summaries",
			"agy.conversation_steps",
			"agy.transcript_fallback",
			"agy.language_server",
		},
		Capabilities: []string{
			"account", "quota", "sessions", "projects", "models", "tokens", "estimated_cost",
		},
		Coverage: []Coverage{
			{Capability: "sessions", State: "available", Source: "agy.conversation_summaries", Reason: "sqlite_summaries"},
			{Capability: "tokens", State: "available", Source: "agy.conversation_steps", Reason: "step_usage_metadata"},
			{Capability: "quota", State: "available", Source: "agy.language_server", Reason: "local_ls_rpc"},
		},
	}
}
