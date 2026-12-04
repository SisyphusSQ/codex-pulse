package providerquery

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

const MaxRangeDays = 366

// NewSessionSpec 构建非 Codex Provider 统一的会话列表查询校验规范。
func NewSessionSpec() (basequery.Specification, error) {
	return basequery.NewSpecification(basequery.SpecificationConfig{
		DefaultLimit: 50,
		MaxLimit:     100,
		MaxRangeDays: MaxRangeDays,
		SortFields:   []string{"lastActivityAt", "totalTokens", "estimatedCost", "sessionId"},
		FilterFields: []basequery.FilterField{
			{Field: "projectId", Operators: []basequery.FilterOperator{basequery.FilterEqual, basequery.FilterIn}},
			{Field: "modelKey", Operators: []basequery.FilterOperator{basequery.FilterEqual, basequery.FilterIn}},
			{Field: "activity", Operators: []basequery.FilterOperator{basequery.FilterEqual}},
		},
		DefaultSort: []basequery.SortTerm{{Field: "lastActivityAt", Direction: basequery.SortDescending}},
		TieBreaker:  basequery.SortTerm{Field: "sessionId", Direction: basequery.SortDescending},
	})
}

// NewProjectSpec 构建非 Codex Provider 统一的项目列表查询校验规范。
func NewProjectSpec() (basequery.Specification, error) {
	return basequery.NewSpecification(basequery.SpecificationConfig{
		DefaultLimit: 50,
		MaxLimit:     100,
		MaxRangeDays: MaxRangeDays,
		SortFields:   []string{"lastActivityAt", "totalTokens", "estimatedCost", "displayName", "projectKey"},
		FilterFields: []basequery.FilterField{
			{Field: "projectId", Operators: []basequery.FilterOperator{basequery.FilterEqual, basequery.FilterIn}},
			{Field: "confidence", Operators: []basequery.FilterOperator{basequery.FilterEqual, basequery.FilterIn}},
		},
		DefaultSort: []basequery.SortTerm{{Field: "lastActivityAt", Direction: basequery.SortDescending}},
		TieBreaker:  basequery.SortTerm{Field: "projectKey", Direction: basequery.SortDescending},
	})
}

// UsageRange 规范化本地日期范围或精确 UTC 时间范围。
func UsageRange(local basequery.LocalDateRange, exact *basequery.UTCTimeRange) (*basequery.UTCTimeRange, error) {
	if exact != nil {
		if local != (basequery.LocalDateRange{}) {
			return nil, basequery.NewValidationFailure("range", nil)
		}
		return basequery.NormalizeExactTimeRange(*exact, MaxRangeDays)
	}
	return basequery.NormalizeLocalDateRange(local, MaxRangeDays)
}

// ValidTrendGranularity 校验趋势分桶粒度是否合法。
func ValidTrendGranularity(value usagecost.TrendGranularity) bool {
	return value == usagecost.TrendHour || value == usagecost.TrendDay ||
		value == usagecost.TrendWeek || value == usagecost.TrendMonth
}

// BucketBounds 计算给定毫秒时间戳在指定时区和趋势粒度下的桶起止时间。
func BucketBounds(atMS int64, location *time.Location, granularity usagecost.TrendGranularity) (time.Time, time.Time) {
	at := time.UnixMilli(atMS).In(location)
	if granularity == usagecost.TrendHour {
		// Floor in the event's actual offset. A clock change can split a civil hour.
		start := at.Add(-time.Duration(at.Minute())*time.Minute - time.Duration(at.Second())*time.Second - time.Duration(at.Nanosecond()))
		end := start.Add(time.Hour)
		from, until := at.ZoneBounds()
		if !from.IsZero() && start.Before(from) {
			start = from
		}
		if !until.IsZero() && end.After(until) {
			end = until
		}
		return start, end
	}
	start := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, location)
	switch granularity {
	case usagecost.TrendWeek:
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		return start, start.AddDate(0, 0, 7)
	case usagecost.TrendMonth:
		start = time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, location)
		return start, start.AddDate(0, 1, 0)
	default:
		return start, start.AddDate(0, 0, 1)
	}
}

// TrendKey 格式化趋势桶的展示键值。
func TrendKey(value time.Time, granularity usagecost.TrendGranularity) string {
	switch granularity {
	case usagecost.TrendHour:
		return value.Format("2006-01-02T15:04-07:00")
	case usagecost.TrendDay:
		return value.Format("2006-01-02")
	case usagecost.TrendWeek:
		year, week := value.ISOWeek()
		return strconv.FormatInt(int64(year), 10) + "-W" + Pad2(week)
	default:
		return value.Format("2006-01")
	}
}

// Pad2 将小于 10 的非负整数补零为两位字符串。
func Pad2(value int) string {
	if value < 10 {
		return "0" + strconv.Itoa(value)
	}
	return strconv.Itoa(value)
}

// Page 解析并校验分页请求与游标指纹/快照代际一致性。
func Page(request basequery.PageRequest, generation int64, fingerprint string) (int, int, error) {
	limit := request.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		return 0, 0, basequery.NewValidationFailure("page.limit", nil)
	}
	offset := 0
	if request.Cursor != nil {
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(*request.Cursor)
		if decodeErr != nil {
			return 0, 0, basequery.NewValidationFailure("page.cursor", nil)
		}
		parts := strings.Split(string(decoded), ":")
		if len(parts) != 3 || parts[2] != fingerprint {
			return 0, 0, basequery.NewValidationFailure("page.cursor", nil)
		}
		parsedGeneration, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || parsedGeneration != generation {
			return 0, 0, basequery.NewValidationFailure("page.cursor", nil)
		}
		offset, err = strconv.Atoi(parts[1])
		if err != nil || offset < 0 {
			return 0, 0, basequery.NewValidationFailure("page.cursor", nil)
		}
	}
	return offset, limit, nil
}

// PageInfo 构造分页响应元数据及下一页游标。
func PageInfo(offset, limit, total int, generation int64, fingerprint string) *basequery.PageInfo {
	hasMore := offset+limit < total
	var next *string
	if hasMore {
		payload := strconv.FormatInt(generation, 10) + ":" + strconv.Itoa(offset+limit) + ":" + fingerprint
		value := base64.RawURLEncoding.EncodeToString([]byte(payload))
		next = &value
	}
	return &basequery.PageInfo{Limit: limit, HasMore: hasMore, NextCursor: next}
}

// QueryFingerprint 为排序、筛选和时间范围生成 16 位十六进制游标指纹。
func QueryFingerprint(request basequery.ValidatedRequest) string {
	var builder strings.Builder
	for _, term := range request.Sort {
		builder.WriteString(term.Field)
		builder.WriteByte('=')
		builder.WriteString(string(term.Direction))
		builder.WriteByte(';')
	}
	for _, filter := range request.Filters {
		builder.WriteString(filter.Field)
		builder.WriteByte('=')
		builder.WriteString(string(filter.Operator))
		builder.WriteByte(':')
		builder.WriteString(strings.Join(filter.Values, ","))
		builder.WriteByte(';')
	}
	if request.TimeRange != nil {
		builder.WriteString(strconv.FormatInt(request.TimeRange.StartAtMS, 10))
		builder.WriteByte(':')
		builder.WriteString(strconv.FormatInt(request.TimeRange.EndAtMS, 10))
		builder.WriteByte(':')
		builder.WriteString(request.TimeRange.TimeZone)
	}
	return DigestString(builder.String())[:16]
}

// SlicePage 安全截取切片的指定页区间。
func SlicePage[T any](items []T, offset, limit int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}

// ActivityBoundaries 按事件数量返回首末活动时间（空集返回 NotApplicable）。
func ActivityBoundaries(count, first, last int64) (basequery.NumericValue, basequery.NumericValue) {
	if count == 0 {
		return Unknown(basequery.NumericMilliseconds, basequery.UnknownNotApplicable),
			Unknown(basequery.NumericMilliseconds, basequery.UnknownNotApplicable)
	}
	return Known(first, basequery.NumericMilliseconds), Known(last, basequery.NumericMilliseconds)
}

// Known 构造已知数值字段。
func Known(value int64, unit basequery.NumericUnit) basequery.NumericValue {
	numeric, err := basequery.KnownNumeric(value, unit)
	if err != nil {
		return Unknown(unit, basequery.UnknownUnavailable)
	}
	return numeric
}

// Unknown 构造未知数值字段。
func Unknown(unit basequery.NumericUnit, reason basequery.UnknownReason) basequery.NumericValue {
	numeric, err := basequery.UnknownNumeric(unit, reason)
	if err != nil {
		return basequery.NumericValue{Unit: unit}
	}
	return numeric
}

// ActivityTokens 返回活跃度分布中的 Token 数值（存在未知总量事件时返回 unavailable）。
func ActivityTokens(tokens int64, incomplete bool) basequery.NumericValue {
	if incomplete {
		return Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	return Known(tokens, basequery.NumericTokens)
}

// CompleteMeta 构造 complete 响应元数据。
func CompleteMeta(page *basequery.PageInfo) basequery.ResponseMeta {
	meta, err := basequery.NewResponseMeta(basequery.ResponseComplete, page, nil)
	if err != nil {
		return basequery.ResponseMeta{Status: basequery.ResponseComplete}
	}
	return meta
}

// PartialMeta 构造 partial 响应元数据。
func PartialMeta(page *basequery.PageInfo) basequery.ResponseMeta {
	meta, err := basequery.NewResponseMeta(basequery.ResponsePartial, page, []basequery.ErrorCode{basequery.ErrorPartial})
	if err != nil {
		return basequery.ResponseMeta{Status: basequery.ResponsePartial}
	}
	return meta
}

// EmptyUsageTotals 返回空事件集合对应的零值 UsageTotals。
func EmptyUsageTotals() usagecost.UsageTotals {
	return usagecost.UsageTotals{
		TurnCount:          Known(0, basequery.NumericCount),
		InputTokens:        Known(0, basequery.NumericTokens),
		CachedInputTokens:  Known(0, basequery.NumericTokens),
		OutputTokens:       Known(0, basequery.NumericTokens),
		ReasoningTokens:    Known(0, basequery.NumericTokens),
		TotalTokens:        Known(0, basequery.NumericTokens),
		EstimatedUSDMicros: Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable),
		PricedTurnCount:    Known(0, basequery.NumericCount),
		UnpricedTurnCount:  Known(0, basequery.NumericCount),
		FirstActivityAtMS:  Unknown(basequery.NumericMilliseconds, basequery.UnknownNotApplicable),
		LastActivityAtMS:   Unknown(basequery.NumericMilliseconds, basequery.UnknownNotApplicable),
	}
}

// UnavailableSessionUsageTotals 返回缺少用量事件的会话占位 UsageTotals。
func UnavailableSessionUsageTotals(lastActivityAtMS int64) usagecost.UsageTotals {
	return usagecost.UsageTotals{
		InputTokens:        Unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		CachedInputTokens:  Unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		OutputTokens:       Unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		ReasoningTokens:    Unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		TotalTokens:        Unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		EstimatedUSDMicros: Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable),
		PricedTurnCount:    Known(0, basequery.NumericCount),
		UnpricedTurnCount:  Known(0, basequery.NumericCount),
		FirstActivityAtMS:  Unknown(basequery.NumericMilliseconds, basequery.UnknownNotApplicable),
		LastActivityAtMS:   Known(lastActivityAtMS, basequery.NumericMilliseconds),
	}
}

// DigestString 计算字符串的 SHA-256 十六进制摘要。
func DigestString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// FallbackSessionTitle 返回缺少标题时的兜底会话名称。
func FallbackSessionTitle(at int64) string {
	return "未命名会话 " + time.UnixMilli(at).Format("01-02 15:04")
}

func CompareInt64(left, right int64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func ContainsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func DuplicateStrings(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func MinPositive(current, candidate int64) int64 {
	if current == 0 || (candidate > 0 && candidate < current) {
		return candidate
	}
	return current
}

func MaxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func MinInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func MaxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
