package reporting_vo

import reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"

// SyncView 只显示当前采集客户端的提交进度，不接受其他客户端ID。
type SyncView struct {
	CodexRoles                bool   `json:"codex_session_roles_v1"`
	CodexRolloutPages         bool   `json:"codex_rollout_pages_v1"`
	CodexOwnership            bool   `json:"codex_owned_usage_v1"`
	CodexSpawnUsage           bool   `json:"codex_spawn_usage_v1"`
	OpenCodeSummary           bool   `json:"opencode_summary_v1"`
	CapacityEvidence          bool   `json:"capacity_evidence_v1"`
	AccountUsageWindowsV2     bool   `json:"account_usage_windows_v2"`
	PaidCredits               bool   `json:"paid_credits"`
	MultiProviderAccountUsage bool   `json:"multi_provider_account_usage"`
	ProtocolVersion           int    `json:"protocol_version"`
	LastReceivedAtMS          *int64 `json:"last_received_at_ms"`
	Batches                   int64  `json:"batches"`
}

// ReportingBatchRequest 是网络 contract 的独立请求 VO；controller 显式转换至 DTO。
type ReportingBatchRequest reportingv1.Batch
type ReportingReceiptView struct {
	Version      int    `json:"version"`
	BatchID      string `json:"batch_id"`
	ReceivedAtMS int64  `json:"received_at_ms"`
}

// ProjectAssociationRequest 的标识是中心项目键；空 TargetID 明确解除所选项目的关联。
type ProjectAssociationRequest struct {
	ProjectIDs []string `json:"project_ids"`
	TargetID   string   `json:"target_id"`
}
