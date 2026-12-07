// Package quotaevidence 只描述采集与上报事实，不包含预测计算。
package quotaevidence

import (
	"errors"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

const DayMS = int64(86_400_000)
const MaxFacts = 200_000
const MaxObservations = 100_000

var ErrBudget = errors.New("quota evidence exceeds budget")

// Usage 保留 Provider 原始分量关系；nil 与零不同。
type Usage struct {
	Input, CacheRead, CacheWrite, Output, Reasoning, Total *int64
}

// Fact 是已确认账号内的一笔消费；Pool 为空的消费仍参与覆盖判断。
type Fact struct {
	ID, Model, Pool, Epoch string
	AtMS, AvailableAtMS    int64
	Usage                  Usage
}

// Observation 是来源仲裁后的实际观测，不接受曲线插值或 legacy 关联点。
type Observation struct {
	AtMS, StartMS, ResetMS int64
	UsedPercent            float64
	Epoch, Rule            string
	Trusted                bool
}

// Coverage 是来源明确确认的完整消费范围，不由消费数量推断。
type Coverage struct {
	Source                           string
	FromMS, ThroughMS, AvailableAtMS int64
	Epoch                            string
	Complete                         bool
}

type SourceEvidence struct {
	Rule         string
	Models       []reportingv1.CapacityModel
	Facts        []Fact
	Coverage     []Coverage
	Observations map[string][]Observation
	Reason       string
	Rules        map[string]string
}
