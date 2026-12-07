package agyprovider

import (
	"encoding/json/v2"
	"testing"
	"time"
)

func TestCapacityModelsRequireOfficialMembershipAndKeepWindows(t *testing.T) {
	at := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).UnixMilli()
	var family LSGroupedModel
	if err := json.Unmarshal([]byte(`{"displayName":"Gemini 4 Carbon","supportedThinkingLevels":[{"thinkingSuffix":"high"}]}`), &family); err != nil {
		t.Fatal(err)
	}
	result := LSSandwichResult{Status: LSUserStatus{GroupedModels: map[string]LSGroupedModel{"gemini-4-carbon": family}, ClientModelConfigs: []LSClientModelConfig{{Label: "Gemini 4 Carbon (High)", ModelID: "gemini-4-carbon-high", ModelOrAlias: &LSModelOrAlias{Model: "MODEL_PLACEHOLDER_M427"}, QuotaInfo: &LSQuotaInfo{RemainingFraction: new(.8), ResetTime: time.UnixMilli(at + 3600000).UTC().Format(time.RFC3339)}}}}, QuotaSummary: LSQuotaSummary{Groups: []LSQuotaGroup{{DisplayName: "Gemini Models", Description: "Models within this group: Gemini 4 Carbon", Buckets: []LSQuotaBucket{{Window: "5h", RemainingFraction: new(.8)}, {Window: "weekly", RemainingFraction: new(.5), ResetTime: time.UnixMilli(at + 86400000).UTC().Format(time.RFC3339)}}}}}}
	models := capacityModels(result, at)
	if len(models) != 1 || models[0].PoolID == "" || len(models[0].Windows) != 2 || models[0].Windows[0].Minutes != 300 || models[0].Windows[0].Observations[0].ResetMS != 0 || len(models[0].Aliases) != 1 {
		t.Fatal(models)
	}
	result.QuotaSummary.Groups[0].Description = "a similarly named pool, with identical percentages"
	models = capacityModels(result, at)
	if models[0].PoolID != "" || len(models[0].Windows) != 0 {
		t.Fatal("guessed pool membership", models)
	}
	result.QuotaSummary.Groups[0].Description = "Models within this group: Gemini 4 Carbon"
	result.QuotaSummary.Groups = append(result.QuotaSummary.Groups, result.QuotaSummary.Groups[0])
	models = capacityModels(result, at)
	if models[0].PoolID != "" {
		t.Fatal("ambiguous pool membership accepted", models)
	}
}
