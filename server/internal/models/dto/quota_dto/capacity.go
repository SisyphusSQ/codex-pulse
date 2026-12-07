package quota_dto

type CapacityFact struct {
	ID                                                     string
	AtMS                                                   int64
	Matched                                                bool
	Model                                                  *string
	Input, CacheRead, CacheWrite, Output, Reasoning, Total *int64
}
