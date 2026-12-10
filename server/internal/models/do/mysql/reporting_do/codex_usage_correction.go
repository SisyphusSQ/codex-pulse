package reporting_do

type CodexUsageCorrection struct {
	ID                               string `gorm:"primaryKey"`
	SessionKey                       string
	ObservedAtMS, OldTotal, NewTotal int64
}

func (CodexUsageCorrection) TableName() string { return "pulse_codex_usage_corrections" }
