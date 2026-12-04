package reporting_do

const (
	RetiredVersionKindUsageGeneration = "usage_generation"
	RetiredVersionKindPayloadKey      = "payload_key"
)

// RetiredVersion 记录切代或换主后待后台按键精准回收的旧版本与分段快照键。
type RetiredVersion struct {
	Kind        string `gorm:"primaryKey"`
	TargetKey   string `gorm:"primaryKey"`
	SessionKey  string `gorm:"primaryKey"`
	RetiredAtMS int64
}

func (RetiredVersion) TableName() string { return "pulse_retired_versions" }
