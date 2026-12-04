package store

import (
	"context"
	"strings"

	"gorm.io/gorm"

	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

func dshRegistryObjects() []storeschema.Object {
	return []storeschema.Object{
		{ObjectType: "table", Name: "agent_provider_snapshots", Statement: strings.ReplaceAll(currentAgentProviderSnapshotStatement(), grokProviderCheck, "('codex','cursor','grok','dsh')")},
		{ObjectType: "table", Name: "agent_provider_sources", Statement: strings.ReplaceAll(currentAgentProviderSourceStatement(), grokProviderCheck, "('codex','cursor','grok','dsh')")},
	}
}

func currentDSHProviderSchemaObjects() []storeschema.Object {
	objects := currentProviderSchemaObjects()
	for i := range objects {
		for _, registry := range dshRegistryObjects() {
			if objects[i].Name == registry.Name {
				objects[i] = registry
			}
		}
	}
	return append(objects, currentDSHTitleSchemaObjects()...)
}

func migrateDSHForV36(ctx context.Context, transaction *gorm.DB) error {
	// 固定 DDL 仅扩大客户端白名单；既有事实与旧 migration checksum 不变。
	for _, object := range dshRegistryObjects() {
		if err := rebuildTableCopyAll(ctx, transaction, object, object.Name+"_v35"); err != nil {
			return err
		}
	}
	return storeschema.EnsureObjects(ctx, transaction.WithContext(ctx), dshProviderSchemaObjects)
}
