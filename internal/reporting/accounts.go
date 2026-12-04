package reporting

import (
	"context"
	"encoding/hex"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

// AccountIdentity 来自已有可信读取及 confirmed scope，不能从凭据或当前邮箱猜测。
// 它只进入 Go 上报边界与私有 reporting.db，不通过 CoreService 返回 Swift。
type AccountIdentity struct {
	Provider      string `gorm:"primaryKey"`
	LocalScope    string `gorm:"primaryKey"`
	AccountID     string
	Email         *string
	Plan          *string
	ConfirmedAtMS int64
	CollectedAtMS int64
}

func (AccountIdentity) TableName() string { return "reporting_account_identities" }

type AccountIdentitySource interface {
	ReportingAccountIdentities(context.Context) ([]AccountIdentity, error)
}

type accountIdentityKey struct {
	provider   string
	localScope string
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalAccountIdentity(a, b AccountIdentity) bool {
	return a.Provider == b.Provider &&
		a.LocalScope == b.LocalScope &&
		a.AccountID == b.AccountID &&
		equalStringPtr(a.Email, b.Email) &&
		equalStringPtr(a.Plan, b.Plan) &&
		a.ConfirmedAtMS == b.ConfirmedAtMS &&
		a.CollectedAtMS == b.CollectedAtMS
}

func mergeAccountIdentity(previous, value AccountIdentity) (AccountIdentity, bool, error) {
	if previous.AccountID != "" && previous.AccountID != value.AccountID {
		return AccountIdentity{}, false, ErrProtocol
	}
	if previous.AccountID != "" && previous.CollectedAtMS > value.CollectedAtMS {
		return previous, false, nil
	}
	merged := value
	if merged.Email == nil {
		merged.Email = previous.Email
	}
	if merged.Plan == nil {
		merged.Plan = previous.Plan
	}
	if previous.ConfirmedAtMS > 0 {
		merged.ConfirmedAtMS = min(merged.ConfirmedAtMS, previous.ConfirmedAtMS)
	}
	if previous.AccountID != "" && equalAccountIdentity(previous, merged) {
		return previous, false, nil
	}
	return merged, true, nil
}

func loadIdentitiesMap(db *gorm.DB, identities []AccountIdentity) (map[accountIdentityKey]AccountIdentity, error) {
	byProvider := make(map[string][]string)
	seen := make(map[accountIdentityKey]struct{}, len(identities))
	for _, value := range identities {
		key := accountIdentityKey{provider: value.Provider, localScope: value.LocalScope}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		byProvider[value.Provider] = append(byProvider[value.Provider], value.LocalScope)
	}
	out := make(map[accountIdentityKey]AccountIdentity, len(seen))
	for provider, scopes := range byProvider {
		for start := 0; start < len(scopes); start += 500 {
			var rows []AccountIdentity
			if err := db.Where("provider = ? AND local_scope IN ?", provider, scopes[start:min(start+500, len(scopes))]).Find(&rows).Error; err != nil {
				return nil, err
			}
			for _, row := range rows {
				out[accountIdentityKey{provider: row.Provider, localScope: row.LocalScope}] = row
			}
		}
	}
	return out, nil
}

func (s *State) RememberIdentities(ctx context.Context, identities []AccountIdentity) error {
	if len(identities) == 0 {
		return nil
	}
	if len(identities) > 10000 {
		return ErrQueueFull
	}
	for _, value := range identities {
		if value.LocalScope == "default" || value.LocalScope == "" || value.ConfirmedAtMS < 0 || value.CollectedAtMS < value.ConfirmedAtMS {
			return ErrProtocol
		}
		if (reportingv1.Batch{Version: 1, ID: "00000000-0000-0000-0000-000000000000", Accounts: []reportingv1.Account{{Provider: value.Provider, ID: value.AccountID, Email: value.Email, Plan: value.Plan, CollectedAtMS: value.CollectedAtMS}}, Bindings: []reportingv1.AccountBinding{{Provider: value.Provider, LocalScope: value.LocalScope, AccountID: value.AccountID, ConfirmedAtMS: value.ConfirmedAtMS}}}).Validate() != nil {
			return ErrProtocol
		}
	}
	// 先在只读视图核对是否有实际变更或身份冲突；无变化时跳过写事务。
	needWrite := false
	if err := s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		existing, err := loadIdentitiesMap(db, identities)
		if err != nil {
			return err
		}
		for _, value := range identities {
			key := accountIdentityKey{provider: value.Provider, localScope: value.LocalScope}
			merged, changed, err := mergeAccountIdentity(existing[key], value)
			if err != nil {
				return err
			}
			if changed {
				existing[key] = merged
				needWrite = true
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if !needWrite {
		return nil
	}
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		existing, err := loadIdentitiesMap(db, identities)
		if err != nil {
			return err
		}
		dirtyOrder := make([]accountIdentityKey, 0, len(identities))
		dirtySet := make(map[accountIdentityKey]struct{}, len(identities))
		for _, value := range identities {
			key := accountIdentityKey{provider: value.Provider, localScope: value.LocalScope}
			merged, changed, err := mergeAccountIdentity(existing[key], value)
			if err != nil {
				return err
			}
			if !changed {
				continue
			}
			existing[key] = merged
			if _, ok := dirtySet[key]; !ok {
				dirtySet[key] = struct{}{}
				dirtyOrder = append(dirtyOrder, key)
			}
		}
		if len(dirtyOrder) == 0 {
			return nil
		}
		toSave := make([]AccountIdentity, 0, len(dirtyOrder))
		for _, key := range dirtyOrder {
			toSave = append(toSave, existing[key])
		}
		return db.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(toSave, 250).Error
	})
}
func (s *State) Identities(ctx context.Context) (out []AccountIdentity, err error) {
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		return db.Order("provider,local_scope").Limit(10001).Find(&out).Error
	})
	if len(out) > 10000 {
		return nil, ErrQueueFull
	}
	return
}

// PublicScope 不暴露安装级 HMAC key，也不把整个 Home 绑定到一个账号。
func (s *State) PublicScope(provider, scope string) string {
	if scope == "default" {
		return "default"
	}
	return s.HomeID("account-scope", provider, scope)
}

// FactsCheckpoint 与不可变批次在一个 writer 事务提交，重启/丢确认不改变 body。
type factsCheckpoint struct {
	Partition, SourceKey string `gorm:"primaryKey"`
	Digest               string
}

func (factsCheckpoint) TableName() string { return "reporting_facts_checkpoints" }
func boundedFactsKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}
