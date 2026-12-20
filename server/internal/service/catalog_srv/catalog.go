package catalog_srv

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	catalog_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/catalog_vo"
	catalog_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/catalog_repo"
	access_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
)

//go:embed models-20261027.json
var publicModels []byte

//go:embed models-20261118.json
var publicModels20261118 []byte

//go:embed models-20261212.json
var publicModels20261212 []byte

//go:embed plans-20261002.json
var publicPlans []byte

//go:embed plans-20261126.json
var publicPlans20261126 []byte

var (
	agyCarbonPhaseCutoffMS = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	agyFlashPhaseCutoffMS  = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
)

type Catalog struct {
	repository *catalog_repo.Catalog
	now        func() time.Time
}

func NewCatalog(repository *catalog_repo.Catalog) *Catalog {
	return &Catalog{repository: repository, now: time.Now}
}
func (s *Catalog) Current(ctx context.Context, p access_dto.Principal) (out catalog_vo.Response, err error) {
	if err = access_srv.RequireAdmin(p); err != nil {
		return
	}
	err = s.repository.Snapshot(ctx, func(ctx context.Context) error {
		out, err = s.current(ctx)
		return err
	})
	return
}

// 只拼接显式指定的基线和增量，旧的全量快照不重复导入。
func readSnapshots[T any](baseline []byte, additions ...[]byte) ([]T, error) {
	var all []T
	if err := json.Unmarshal(baseline, &all, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("baseline: %w", err)
	}
	for i, snapshot := range additions {
		var rows []T
		if err := json.Unmarshal(snapshot, &rows, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("addition %d: %w", i, err)
		}
		all = append(all, rows...)
	}
	return all, nil
}

func (s *Catalog) current(ctx context.Context) (out catalog_vo.Response, err error) {
	out.Version = "reference-2026-12-20"
	out.Models, err = readSnapshots[catalog_vo.Model](publicModels, publicModels20261118, publicModels20261212)
	if err != nil {
		return out, fmt.Errorf("read public model catalog: %w", err)
	}
	out.Plans, err = readSnapshots[catalog_vo.Plan](publicPlans, publicPlans20261126)
	if err != nil {
		return out, fmt.Errorf("read public plan catalog: %w", err)
	}
	openAICatalog := pricing.BuiltinOpenAICatalog()
	for _, version := range openAICatalog {
		for _, m := range version.Models {
			if m.MatchKind != pricing.ModelMatchExact {
				continue
			}
			out.Models = append(out.Models, catalog_vo.Model{Key: "codex:" + m.ModelPattern + ":" + version.PricingVersion, Provider: "codex", Model: m.ModelPattern, Mode: "Standard · 本机历史基础文本", Currency: "USD", Unit: "1M tokens", InputPrice: amount(m.InputMicrosPerMillion), CachedPrice: amount(m.CachedInputMicrosPerMillion), OutputPrice: amount(m.OutputMicrosPerMillion), Version: version.PricingVersion, SourceURL: version.SourceURL, VerifiedAtMS: version.VerifiedAtMS, EffectiveFromMS: new(version.EffectiveFromMS), Evidence: "historical", Notes: "本机历史计算目录；不推断Fast、长上下文或缓存写入费率。"})
			out.Models = append(out.Models, catalog_vo.Model{Key: "dsh:" + m.ModelPattern + ":" + version.PricingVersion,
				Provider: "dsh", Model: m.ModelPattern, Mode: "OpenAI Standard · API 公价估算", Currency: "USD", Unit: "1M tokens",
				InputPrice: amount(m.InputMicrosPerMillion), CachedPrice: amount(m.CachedInputMicrosPerMillion), OutputPrice: amount(m.OutputMicrosPerMillion),
				Version: version.PricingVersion, SourceURL: version.SourceURL, VerifiedAtMS: version.VerifiedAtMS,
				EffectiveFromMS: new(version.EffectiveFromMS), Evidence: "historical",
				Notes: "适用于 DSH openai-codex 路由，按请求时间选择历史价格；不是 Codex 订阅实际扣费或额度，不推断 Fast、长上下文或缓存写入费率。"})
			if version.PricingVersion == openAICatalog[len(openAICatalog)-1].PricingVersion {
				reference := out.Models[len(out.Models)-1]
				reference.Key += ":reference"
				reference.Evidence = "current"
				out.Models = append(out.Models, reference)
			}
		}
	}
	for _, m := range pricing.BuiltinCursorModelRates() {
		out.Models = append(out.Models, catalog_vo.Model{Key: "cursor:" + m.ModelID + ":" + pricing.CursorPricingVersion, Provider: "cursor", Model: m.ModelID, Mode: "本机参考目录", Currency: "USD", Unit: "1M tokens", InputPrice: amount(new(m.InputMicros)), CachedPrice: amount(new(m.CacheReadMicros)), CacheWritePrice: amount(m.CacheWriteMicros), OutputPrice: amount(new(m.OutputMicros)), Version: pricing.CursorPricingVersion, SourceURL: pricing.CursorPricingSourceURL, VerifiedAtMS: pricing.CursorPricingVerifiedAtMS, Evidence: "historical", Notes: "已上报统计继续使用其费率证据；当前参考价单独展示。"})
	}
	for _, m := range pricing.BuiltinGrokModelRates() {
		out.Models = append(out.Models, catalog_vo.Model{Key: "grok:" + m.ModelID + ":" + pricing.GrokPricingVersion, Provider: "grok", Model: m.ModelID, Mode: "本机参考目录", Currency: "USD", Unit: "1M tokens", InputPrice: amount(new(m.InputMicros)), CachedPrice: amount(new(m.CachedMicros)), OutputPrice: amount(new(m.OutputMicros)), Version: pricing.GrokPricingVersion, SourceURL: pricing.GrokPricingSourceURL, VerifiedAtMS: pricing.GrokPricingVerifiedAtMS, Evidence: "historical"})
	}

	for _, m := range pricing.DSHReferenceRates() {
		out.Models = append(out.Models, catalog_vo.Model{Key: "dsh:" + m.ModelID + ":" + pricing.DSHPriceVersion, Provider: "dsh", Model: m.ModelID, Mode: "按请求时间适用峰谷价", Currency: "USD", Unit: "1M tokens", InputPrice: amount(new(m.InputMicros)), CachedPrice: amount(new(m.CachedMicros)), OutputPrice: amount(new(m.OutputMicros)), Version: pricing.DSHPriceVersion, SourceURL: pricing.DSHPriceSource, VerifiedAtMS: pricing.DSHPricingVerifiedAtMS, Evidence: "historical", Notes: "北京时间工作日09–12、14–18为峰时；周末、中国法定节假日和其余时间为谷时。缺少历史价格或缓存计数时不估价。"})
	}
	nowMS := time.Now().UnixMilli()
	if s.now != nil {
		nowMS = s.now().UnixMilli()
	}
	out.Models = append(out.Models, agyCatalogModels(nowMS)...)
	evidence, err := s.repository.Prices(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range evidence {
		a, b, c, d := amount(r.InputPrice), amount(r.CachedPrice), amount(r.CacheWritePrice), amount(r.OutputPrice)
		row := catalog_vo.Model{Key: reportingv1.Key("price-evidence", r.Provider, r.Model, r.PricingVersion, value(a), value(b), value(c), value(d)), Provider: r.Provider, Model: r.Model, Mode: "已上报历史费率", Currency: "USD", Unit: "1M tokens", InputPrice: a, CachedPrice: b, CacheWritePrice: c, OutputPrice: d, Version: r.PricingVersion, Evidence: "historical", Notes: "来自已接受的结构化费率证据；没有额外官方核对时间，不改写历史成本。"}
		isTier := r.Provider == "agy" && pricing.IsAGYHeliumTier(r.Model)
		duplicate := false
		for _, ref := range out.Models {
			if ref.Provider != r.Provider || ref.Version != r.PricingVersion || (ref.Model != r.Model && !(isTier && ref.Model == pricing.AGYHeliumBase)) {
				continue
			}
			if !sameAmount(ref.InputPrice, a) || !sameAmount(ref.CachedPrice, b) || !sameAmount(ref.CacheWritePrice, c) || !sameAmount(ref.OutputPrice, d) {
				continue
			}
			if ref.Model == r.Model {
				duplicate = true
				break
			}
			// 保留档位深链，只有完全匹配目录版本和费率时才引用官方证据。
			if ref.Evidence == "current" {
				row.SourceURL, row.VerifiedAtMS, row.Notes = ref.SourceURL, ref.VerifiedAtMS, ref.Notes
			}
		}
		if !duplicate {
			out.Models = append(out.Models, row)
		}
	}
	observed, err := s.repository.Models(ctx)
	if err != nil {
		return out, err
	}
	known := make(map[string]bool)
	for _, m := range out.Models {
		if m.Evidence == "current" {
			known[m.Provider+"\x00"+strings.ToLower(m.Model)] = true
		}
	}
	for _, m := range observed {
		if m.Provider == "agy" {
			m.Model = *pricing.AGYModelKey(&m.Model)
		}
		if known[m.Provider+"\x00"+strings.ToLower(m.Model)] {
			continue
		}
		if m.Provider == "agy" {
			if _, ok := pricing.AGYRateAt(m.Model, nowMS); ok {
				continue
			}
		}
		known[m.Provider+"\x00"+strings.ToLower(m.Model)] = true
		out.Models = append(out.Models, catalog_vo.Model{Key: m.Provider + ":observed:" + m.Model, Provider: m.Provider, Model: m.Model, Mode: "已观测 · 参考价未知", Currency: "USD", Unit: "未知", Evidence: "observed", Notes: "保留实际模型名；没有匹配公开价格证据，不猜价或视为免费。"})
	}
	if err := applyModelReleases(out.Models); err != nil {
		return out, err
	}
	slices.SortFunc(out.Models, compareModelRelease)
	return out, nil
}
func amount(v *int64) *string {
	if v == nil {
		return nil
	}
	whole := strconv.FormatInt(*v/1_000_000, 10)
	fraction := strings.TrimRight(fmt.Sprintf("%06d", *v%1_000_000), "0")
	if fraction != "" {
		whole += "." + fraction
	}
	return &whole
}

func value(v *string) string {
	if v == nil {
		return "null"
	}
	return *v
}
func sameAmount(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func agyCatalogModels(nowMS int64) []catalog_vo.Model {
	rates := pricing.AGYReferenceRatesAt(nowMS)
	out := make([]catalog_vo.Model, 0, len(rates)*2)
	const agyNotes = "Antigravity 公开 API 参考价格目录，按请求时间适用生效阶段单价；不是实际订阅账单，未收录模型保持未定价。"
	probes := []int64{pricing.AGYPricingVerifiedAtMS, agyCarbonPhaseCutoffMS, agyFlashPhaseCutoffMS}
	for _, ref := range rates {
		seenVersions := map[string]bool{}
		var effective *int64
		currentRate, ok := pricing.AGYRateAt(ref.ModelID, nowMS)
		if !ok {
			continue
		}
		currentVersion := currentRate.PricingVersion()
		source, verified := pricing.AGYPriceSource, pricing.AGYPricingVerifiedAtMS
		history := probes
		if ref.ModelID == pricing.AGYHeliumBase {
			// 公告仅给出发布日期，不能将旧价格表的分段日期当成 Helium 的生效时间。
			source, verified = "https://ai.google.dev/gemini-api/docs/pricing#gemini-helium", pricing.AGYCatalogVerifiedAtMS
			history = []int64{verified}
		}
		for _, probe := range history {
			rate, ok := pricing.AGYRateAt(ref.ModelID, probe)
			if !ok {
				continue
			}
			version := rate.PricingVersion()
			if seenVersions[version] {
				continue
			}
			seenVersions[version] = true
			var from *int64
			if ref.ModelID != pricing.AGYHeliumBase {
				from = &probe
			}
			if version == currentVersion {
				effective = from
			}
			mode := "Antigravity · API 公价估算"
			if rate.Phase != "" {
				mode = "Antigravity · API 公价估算 (" + rate.Phase + ")"
			}
			out = append(out, catalog_vo.Model{
				Key:             "agy:" + ref.ModelID + ":" + version,
				Provider:        "agy",
				Model:           ref.ModelID,
				Mode:            mode,
				Currency:        "USD",
				Unit:            "1M tokens",
				InputPrice:      amount(new(rate.InputMicros)),
				CachedPrice:     amount(new(rate.CachedMicros)),
				OutputPrice:     amount(new(rate.OutputMicros)),
				Version:         version,
				SourceURL:       source,
				VerifiedAtMS:    verified,
				EffectiveFromMS: from,
				Evidence:        "historical",
				Notes:           agyNotes,
			})
		}
		mode := "Antigravity · API 参考目录"
		if currentRate.Phase != "" {
			mode = "Antigravity · API 参考目录 (" + currentRate.Phase + ")"
		}
		out = append(out, catalog_vo.Model{
			Key:             "agy:" + ref.ModelID + ":" + currentVersion + ":reference",
			Provider:        "agy",
			Model:           ref.ModelID,
			Mode:            mode,
			Currency:        "USD",
			Unit:            "1M tokens",
			InputPrice:      amount(new(currentRate.InputMicros)),
			CachedPrice:     amount(new(currentRate.CachedMicros)),
			OutputPrice:     amount(new(currentRate.OutputMicros)),
			Version:         currentVersion,
			SourceURL:       source,
			VerifiedAtMS:    verified,
			EffectiveFromMS: effective,
			Evidence:        "current",
			Notes:           agyNotes,
		})
	}
	return out
}
