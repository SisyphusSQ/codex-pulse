package reporting_do

type CodexSpawnEdge struct {
	ID                                            uint64 `gorm:"primaryKey"`
	Kind, OwnerKey, ClientID, ParentKey, ChildKey string
}

func (CodexSpawnEdge) TableName() string { return "pulse_codex_spawn_edges" }
