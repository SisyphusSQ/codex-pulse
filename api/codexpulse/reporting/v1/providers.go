package reportingv1

import "slices"

// ProviderSpec 集中声明中心上报、校验与统计共同遵循的 Provider 契约。
type ProviderSpec struct {
	ID                       string
	SupportsLifecycleCapsule bool
	CapsuleSourceKind        string
	AllowedSourceKinds       []string
}

// Providers 是受支持 Provider 的唯一有序注册表。
const OpenCodeProvider = "opencode"
const OpenCodeSource = "opencode_local"

var Providers = []ProviderSpec{
	{
		ID:                       "codex",
		SupportsLifecycleCapsule: true,
		CapsuleSourceKind:        "light_index",
		AllowedSourceKinds:       []string{"", "light_index", "strict_index"},
	},
	{
		ID:                 "cursor",
		AllowedSourceKinds: []string{"", "cursor_local", "cursor_dashboard"},
	},
	{
		ID:                 "grok",
		AllowedSourceKinds: []string{"", "grok_local"},
	},
	{
		ID:                       "dsh",
		SupportsLifecycleCapsule: true,
		CapsuleSourceKind:        "dsh_local",
		AllowedSourceKinds:       []string{"", "dsh_local"},
	},
	{
		ID:                       "agy",
		SupportsLifecycleCapsule: true,
		CapsuleSourceKind:        "agy_local",
		AllowedSourceKinds:       []string{"", "agy_local"},
	},
	{ID: OpenCodeProvider, AllowedSourceKinds: []string{OpenCodeSource}},
}

var providerRegistry = func() map[string]ProviderSpec {
	index := make(map[string]ProviderSpec, len(Providers))
	for _, spec := range Providers {
		index[spec.ID] = spec
	}
	return index
}()

// ProviderIDs 返回按注册表顺序排列的所有受支持 Provider ID 副本。
func ProviderIDs() []string {
	ids := make([]string, len(Providers))
	for i, spec := range Providers {
		ids[i] = spec.ID
	}
	return ids
}

// LookupProvider 返回指定 Provider ID 的契约定义。
func LookupProvider(id string) (ProviderSpec, bool) {
	spec, ok := providerRegistry[id]
	return spec, ok
}

// ValidProvider 报告 id 是否为已注册的受支持 Provider。
func ValidProvider(id string) bool {
	_, ok := providerRegistry[id]
	return ok
}

// SupportsLifecycleCapsule 报告 provider 是否支持吞吐与缓存生命周期胶囊。
func SupportsLifecycleCapsule(provider string) bool {
	spec, ok := providerRegistry[provider]
	return ok && spec.SupportsLifecycleCapsule
}

// SupportsLifecycleCapsuleSource 报告 provider 与 sourceKind 组合是否允许携带生命周期胶囊。
func SupportsLifecycleCapsuleSource(provider, sourceKind string) bool {
	spec, ok := providerRegistry[provider]
	return ok && spec.SupportsLifecycleCapsule && spec.CapsuleSourceKind != "" && sourceKind == spec.CapsuleSourceKind
}

// AllowedSourceKind 报告指定 provider 是否允许该 sourceKind。
func AllowedSourceKind(provider, sourceKind string) bool {
	spec, ok := providerRegistry[provider]
	return ok && slices.Contains(spec.AllowedSourceKinds, sourceKind)
}
