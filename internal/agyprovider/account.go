package agyprovider

import (
	"context"
	"errors"
	"strings"
)

// AccountSnapshot 表达本机 Antigravity 当前登录账号的非持久化展示信息。
// 邮箱原文仅用于前端账号胶囊即时展示，严禁写入本地 SQLite、Preferences 或日志。
type AccountSnapshot struct {
	Email    string
	PlanType string
}

// 每次回退重新发现可执行文件，允许用户在应用运行期间安装 CLI。
func (c *QuotaCollector) fallbackCLI(ctx context.Context, err error) *CLIQuotaClient {
	if c.config.CLI == nil || ctx.Err() != nil || (!errors.Is(err, ErrLSUnavailable) && !errors.Is(err, ErrLSNotFound)) {
		return nil
	}
	return c.config.CLI()
}

func (c *QuotaCollector) knownPlan(ctx context.Context, scope string) string {
	snapshots, err := c.store.AGYQuotaSnapshots(ctx, scope)
	if err == nil {
		for _, snap := range snapshots {
			if snap.AccountScope == scope && snap.PlanType != nil && *snap.PlanType != "" {
				return *snap.PlanType
			}
		}
	}
	return ""
}

// 登录查询和配额刷新遵循相同优先级。CLI 明确退出时不能复用旧账号胶囊。
func (c *QuotaCollector) accountStatus(ctx context.Context) (LSUserStatus, error) {
	status, err := c.client.GetUserStatus(ctx)
	lookupErr := err
	if err == nil && status.AccountIdentity() == "" {
		lookupErr = ErrLSUnavailable
	}
	cli := c.fallbackCLI(ctx, lookupErr)
	if cli == nil {
		return status, err
	}
	status, err = cli.GetUserStatus(ctx)
	if errors.Is(err, ErrCLISignedOut) {
		return LSUserStatus{}, nil
	}
	if err == nil {
		status.PlanName = c.knownPlan(ctx, agyAccountScopeDigest(status.AccountIdentity()))
	}
	return status, err
}

// ReadAccountSnapshot 读取当前本机 Antigravity 账号身份与标准化套餐名称。
func (service *QueryService) ReadAccountSnapshot(ctx context.Context) (AccountSnapshot, error) {
	if service == nil || service.disabled {
		return AccountSnapshot{}, nil
	}
	qc := service.quotaCollector
	if qc != nil && qc.isEnabled() {
		if status, err := qc.accountStatus(ctx); err == nil {
			email := strings.TrimSpace(status.Email)
			plan := NormalizeAGYPlanType(status.PlanName, status.TierName, status.TierID)
			qc.mu.Lock()
			// 切号或退出登录时必须无条件覆盖旧状态（含 plan == ""），防止跨账号套餐名污染。
			qc.lastAccountEmail = email
			qc.lastAccountPlan = plan
			if id := status.AccountIdentity(); id != "" {
				qc.lastAccountScope = agyAccountScopeDigest(id)
			} else {
				qc.lastAccountScope = ""
			}
			qc.mu.Unlock()
			if email != "" || plan != "" {
				return AccountSnapshot{Email: email, PlanType: plan}, nil
			}
			return AccountSnapshot{}, nil
		}
		// 离线时若当前进程曾在本轮会话读取过，可复用内存态并回退持久化 PlanType
		qc.mu.Lock()
		cachedEmail := qc.lastAccountEmail
		cachedPlan := qc.lastAccountPlan
		qc.mu.Unlock()
		if cachedEmail != "" || cachedPlan != "" {
			return AccountSnapshot{Email: cachedEmail, PlanType: cachedPlan}, nil
		}
	}

	// agy_online_enabled 关闭或冷启动离线时，仅从持久化配额快照读回非敏感 PlanType（不含邮箱原文）
	if service.quotaStore != nil {
		if snaps, err := service.quotaStore.AGYQuotaSnapshots(ctx, ""); err == nil && len(snaps) > 0 {
			var latestUpdated int64
			var plan string
			for _, s := range snaps {
				if s.UpdatedAtMS >= latestUpdated && s.PlanType != nil && *s.PlanType != "" {
					latestUpdated = s.UpdatedAtMS
					plan = *s.PlanType
				}
			}
			if plan != "" {
				return AccountSnapshot{PlanType: plan}, nil
			}
		}
	}
	return AccountSnapshot{}, nil
}
