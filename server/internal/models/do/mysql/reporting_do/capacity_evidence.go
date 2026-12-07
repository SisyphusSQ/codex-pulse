package reporting_do

type CapacityEvidence struct {
	ID                                             uint64 `gorm:"primaryKey;autoIncrement"`
	EvidenceKey                                    string
	AccountKey                                     string
	ClientID                                       string
	Provider                                       string
	PoolID                                         string
	Rule                                           string
	SourceEpoch                                    string
	HomeID                                         string
	FromMS, ThroughMS, CollectedAtMS, ReceivedAtMS int64
	FactCount                                      int64
	FactsDigest                                    string
	ModelsJSON                                     *string
}

func (CapacityEvidence) TableName() string { return "pulse_capacity_evidence" }
