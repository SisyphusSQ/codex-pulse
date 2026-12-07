package quota_vo

import "github.com/SisyphusSQ/codex-pulse/server/internal/quotacapacity"

// CapacityResponse 是白名单纯计算结果的 HTTP 表示；不暴露来源路径或凭据。
type CapacityResponse quotacapacity.Response
