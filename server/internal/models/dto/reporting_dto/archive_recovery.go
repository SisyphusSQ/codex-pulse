package reporting_dto

// ArchiveRecoveryTarget 是经外部归档证据核实的会话和当时的来源标记。
type ArchiveRecoveryTarget struct {
	SessionKey string `json:"session_key"`
	SourceID   string `json:"source_id"`
	Revision   int64  `json:"revision"`
	Digest     string `json:"digest"`
}

type ArchiveRecoveryResult struct {
	Apply         bool              `json:"apply"`
	Eligible      int               `json:"eligible"`
	Restored      int               `json:"restored"`
	AlreadyActive int               `json:"already_active"`
	Facts         int64             `json:"facts"`
	TotalTokens   string            `json:"total_tokens"`
	TokensByDay   map[string]string `json:"tokens_by_day"`
}
