package store

import (
	"strings"

	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func codexRole(origin string, parent *string, sourceID string) string {
	switch {
	case parent != nil || origin == "subagent":
		return "subagent"
	case origin == "exec":
		return "exec"
	case strings.HasPrefix(sourceID, storelight.ForkSourcePrefix):
		return "fork"
	case origin == "agent":
		return "agent"
	default:
		return ""
	}
}
