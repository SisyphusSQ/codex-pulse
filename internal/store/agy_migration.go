package store

import (
	"context"
	"strings"

	"gorm.io/gorm"

	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

func agyRegistryObjects() []storeschema.Object {
	return []storeschema.Object{
		{ObjectType: "table", Name: "agent_provider_snapshots", Statement: strings.ReplaceAll(currentAgentProviderSnapshotStatement(), grokProviderCheck, "('codex','cursor','grok','dsh','agy')")},
		{ObjectType: "table", Name: "agent_provider_sources", Statement: strings.ReplaceAll(currentAgentProviderSourceStatement(), grokProviderCheck, "('codex','cursor','grok','dsh','agy')")},
	}
}

func currentAGYProviderSchemaObjects() []storeschema.Object {
	objects := currentDSHProviderSchemaObjects()
	for i := range objects {
		for _, registry := range agyRegistryObjects() {
			if objects[i].Name == registry.Name {
				objects[i] = registry
			}
		}
	}
	return append(objects, agyProviderSchemaObjects...)
}

func migrateAGYForV40(ctx context.Context, transaction *gorm.DB) error {
	// 固定 DDL 仅扩大客户端白名单并建立独立 agy_* 事实表；既有事实与历史 migration checksum 不变。
	for _, object := range agyRegistryObjects() {
		if err := rebuildTableCopyAll(ctx, transaction, object, object.Name+"_v39"); err != nil {
			return err
		}
	}
	return storeschema.EnsureObjects(ctx, transaction.WithContext(ctx), agyProviderSchemaObjects)
}
