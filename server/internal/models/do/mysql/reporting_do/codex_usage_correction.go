package reporting_do

type CodexUsageCorrection struct {
	ID                               string `gorm:"primaryKey"`
	OwnedBasis                       string
	OwnedTotal                       *int64
	SessionKey                       string
	ObservedAtMS, OldTotal, NewTotal int64
}

func (CodexUsageCorrection) TableName() string { return "pulse_codex_usage_corrections" }

func (c CodexUsageCorrection) Effective() int64 {
	if c.OwnedTotal != nil {
		return *c.OwnedTotal
	}
	return c.NewTotal
}
func (c CodexUsageCorrection) Accepts(n int64) bool {
	return n == c.OldTotal || n == c.NewTotal || n == c.Effective()
}
