// Package quotacapacity 计算额度的 Token/API 等效容量，不读取来源、凭据或 runtime。
package quotacapacity

import "github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"

const Version = "quota-capacity-v4"

const (
	DayMS           = int64(86_400_000)
	MaxFacts        = 200_000
	MaxObservations = 100_000
)

type Usage = quotaevidence.Usage
type Fact = quotaevidence.Fact
type Observation = quotaevidence.Observation
type Coverage = quotaevidence.Coverage
type SourceEvidence = quotaevidence.SourceEvidence

// Rates 按未缓存输入、缓存读取、缓存写入、计费输出排列，单位为每百万 Token。
type Rates [4]*int64

type Model struct {
	ID, Name, Pool, Variant string
	Support, Access         string
	AccessAtMS              int64
	// referencePool 保留确认访问前的参考目录归属，回测不能用未来消费推断权限或池。
	referencePool string
	API           Rates
	Official      *Rates
	OfficialUnit  string
}

type Budget struct {
	Unit, Balance string
	UsagePool     string
}

type Input struct {
	PoolName        string
	WindowMinutes   int64
	ReferenceBudget *ReferenceBudget
	// PriceAvailableAtMS 是冻结参考价格在预测时可知的时间；未知时不能回测。
	PriceAvailableAtMS                                         int64
	Provider, Account, Pool, Window, Scope, Rule, PriceVersion string
	EvaluatedAtMS, SnapshotAtMS, StartMS, ResetMS              int64
	RemainingPercent                                           *float64
	PrecisionPP                                                float64
	State, Reason                                              string
	Observations                                               []Observation
	Facts                                                      []Fact
	Coverage                                                   []Coverage
	Models                                                     []Model
	Targets                                                    []string
	Budget                                                     *Budget
}

type Metric struct {
	Value  *string `json:"value"`
	Reason string  `json:"reason"`
}

type Estimate struct {
	Basis         *EstimateBasis `json:"basis,omitempty"`
	Tokens        Metric         `json:"tokens"`
	APIMicros     Metric         `json:"api_micros"`
	FullTokens    Metric         `json:"full_tokens"`
	FullAPIMicros Metric         `json:"full_api_micros"`
	Method        string         `json:"method"`
}

// ReferenceBudget 是明确标注的产品参考假设，不能作为来源实测或扣费预算。
type ReferenceBudget struct {
	FullAPIMicros int64
	Version       string
}

// EstimateBasis 区分校准、小样本和示例假设，金额均为整数微美元字符串。
type EstimateBasis struct {
	Source                string  `json:"source"`
	Version               string  `json:"version"`
	TokenBasis            string  `json:"token_basis"`
	FullAPIMicros         string  `json:"full_api_micros"`
	InputMicrosPerMillion *string `json:"input_micros_per_million,omitempty"`
	BaselineModel         string  `json:"baseline_model,omitempty"`
	BaselineSamples       int64   `json:"baseline_samples,omitempty"`
	UsageFactor           string  `json:"usage_factor,omitempty"`
	SourceURL             string  `json:"source_url,omitempty"`
}

type Scenario struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Pool         string   `json:"pool"`
	Variant      string   `json:"variant"`
	Support      string   `json:"support"`
	Access       string   `json:"access"`
	Estimate     Estimate `json:"estimate"`
	Samples      int64    `json:"samples"`
	RatePPPerUSD *string  `json:"rate_pp_per_usd"`
	Multiplier   *string  `json:"multiplier"`
}

type Evidence struct {
	Intervals  int64    `json:"intervals"`
	SpanMS     int64    `json:"span_ms"`
	ConsumedPP float64  `json:"consumed_pp"`
	FromMS     int64    `json:"from_ms"`
	ThroughMS  int64    `json:"through_ms"`
	Components []string `json:"components"`
	Models     []string `json:"models"`
}

type Result struct {
	PoolName      string     `json:"pool_name,omitempty"`
	WindowMinutes int64      `json:"window_minutes,omitempty"`
	Provider      string     `json:"provider"`
	Account       string     `json:"account"`
	Pool          string     `json:"pool"`
	Window        string     `json:"window"`
	Scope         string     `json:"scope"`
	Rule          string     `json:"rule"`
	PriceVersion  string     `json:"price_version"`
	EvaluatedAtMS int64      `json:"evaluated_at_ms"`
	SnapshotAtMS  int64      `json:"snapshot_at_ms"`
	StartMS       int64      `json:"start_ms"`
	ResetMS       int64      `json:"reset_ms"`
	State         string     `json:"state"`
	Reason        string     `json:"reason"`
	BaselineModel string     `json:"baseline_model"`
	BudgetUnit    string     `json:"budget_unit"`
	Recent        Estimate   `json:"recent"`
	Models        []Scenario `json:"models"`
	Evidence      Evidence   `json:"evidence"`
}

type Constraint struct {
	Pool           string `json:"pool"`
	Model          string `json:"model"`
	Variant        string `json:"variant"`
	Tokens         Metric `json:"tokens"`
	LimitingWindow string `json:"limiting_window"`
}

type Response struct {
	Version       string       `json:"version"`
	EvaluatedAtMS int64        `json:"evaluated_at_ms"`
	Scope         string       `json:"scope"`
	Windows       []Result     `json:"windows"`
	Constraints   []Constraint `json:"constraints"`
}
