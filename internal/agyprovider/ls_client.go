package agyprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	lsCallTimeout            = 6 * time.Second
	lsMaxResponseBytes       = 8 << 20
	lsDefaultOfflineCacheTTL = 30 * time.Second
)

var (
	ErrLSUnavailable    = errors.New("antigravity language server rpc unavailable")
	ErrLSMethodRejected = errors.New("antigravity language server method not allowed")
	ErrAccountMismatch  = errors.New("antigravity account changed during quota fetch")
	agyUltraMultiplier  = regexp.MustCompile(`(?i)\b(5|20)\s*[x×]`)
)

type LSQuotaInfo struct {
	RemainingFraction *float64 `json:"remainingFraction"`
	ResetTime         string   `json:"resetTime"`
	Disabled          bool     `json:"disabled"`
	Description       string   `json:"description"`
}

type LSModelOrAlias struct {
	Model string `json:"model"`
}

type LSClientModelConfig struct {
	Label        string          `json:"label"`
	ModelID      string          `json:"modelId"`
	ModelOrAlias *LSModelOrAlias `json:"modelOrAlias"`
	QuotaInfo    *LSQuotaInfo    `json:"quotaInfo"`
}

type LSUserStatus struct {
	Email              string
	Name               string
	PlanName           string
	TierName           string
	TierID             string
	ClientModelConfigs []LSClientModelConfig
	GroupedModels      map[string]LSGroupedModel
}

// LSGroupedModel 是来源明确列出的模型与 thinking 档位关系。
type LSGroupedModel struct {
	DisplayName             string `json:"displayName"`
	SupportedThinkingLevels []struct {
		ThinkingSuffix string `json:"thinkingSuffix"`
	} `json:"supportedThinkingLevels"`
}

func (s LSUserStatus) AccountIdentity() string {
	if e := strings.TrimSpace(s.Email); e != "" {
		return strings.ToLower(e)
	}
	return strings.ToLower(strings.TrimSpace(s.Name))
}

type LSQuotaBucket struct {
	BucketID          string   `json:"bucketId"`
	DisplayName       string   `json:"displayName"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remainingFraction"`
	ResetTime         string   `json:"resetTime"`
	Disabled          bool     `json:"disabled"`
	Description       string   `json:"description"`
}

type LSQuotaGroup struct {
	DisplayName string          `json:"displayName"`
	Description string          `json:"description"`
	Buckets     []LSQuotaBucket `json:"buckets"`
}

type LSQuotaSummary struct {
	Groups  []LSQuotaGroup  `json:"groups"`
	Buckets []LSQuotaBucket `json:"buckets"`
}

// LSSandwichResult 是经过 GetUserStatus -> RetrieveUserQuotaSummary -> GetUserStatus 夹心校验的可信结果。
type LSSandwichResult struct {
	Status       LSUserStatus
	QuotaSummary LSQuotaSummary
	PlanType     string
}

// LSClient 严格限定仅向本机回环 Language Server 发起 GetUserStatus 与 RetrieveUserQuotaSummary 只读 RPC。
type LSClient struct {
	discoverer  *LSDiscoverer
	httpClient  *http.Client
	now         func() time.Time
	negativeTTL time.Duration

	mu             sync.Mutex
	endpoint       *LSEndpoint
	negativeAt     time.Time
	negativeErr    error
	discoverFlight *endpointDiscoverFlight
}

type endpointDiscoverFlight struct {
	done     chan struct{}
	endpoint LSEndpoint
	err      error
}

func NewLSClient(discoverer *LSDiscoverer, httpClient *http.Client) *LSClient {
	if httpClient == nil {
		httpClient = newLoopbackHTTPClient(lsCallTimeout)
	}
	return &LSClient{
		discoverer:  discoverer,
		httpClient:  httpClient,
		now:         time.Now,
		negativeTTL: lsDefaultOfflineCacheTTL,
	}
}

// FetchAccountAndQuota 执行账号夹心校验：
// GetUserStatus -> RetrieveUserQuotaSummary({forceRefresh}) -> GetUserStatus，
// 切号竞态下直接丢弃脏观测并返回 ErrAccountMismatch。
// 常规自动刷新传入 forceRefresh=false，不要求 LS 强制刷新；仅显式手动刷新传 forceRefresh=true。
func (c *LSClient) FetchAccountAndQuota(ctx context.Context, forceRefresh bool) (LSSandwichResult, error) {
	result, _, err := c.fetchWithIdentity(ctx, forceRefresh)
	return result, err
}

// 首次确认的账号仅用于限制 CLI 回退。后续 RPC 失败时仍不对外返回未校验的额度。
func (c *LSClient) fetchWithIdentity(ctx context.Context, forceRefresh bool) (LSSandwichResult, string, error) {
	before, err := c.getUserStatus(ctx, forceRefresh)
	if err != nil {
		return LSSandwichResult{}, "", err
	}
	beforeID := before.AccountIdentity()
	if beforeID == "" {
		return LSSandwichResult{}, "", ErrLSUnavailable
	}
	summary, err := c.RetrieveUserQuotaSummary(ctx, forceRefresh)
	if err != nil {
		return LSSandwichResult{}, beforeID, err
	}
	after, err := c.getUserStatus(ctx, false)
	if err != nil {
		return LSSandwichResult{}, beforeID, err
	}
	afterID := after.AccountIdentity()
	if afterID == "" || afterID != beforeID {
		return LSSandwichResult{}, "", ErrAccountMismatch
	}
	// 以第二次状态为准（确保模型配置与最新账号一致），并补全计划名
	status := after
	if status.PlanName == "" {
		status.PlanName = before.PlanName
	}
	if status.TierName == "" {
		status.TierName = before.TierName
	}
	if status.TierID == "" {
		status.TierID = before.TierID
	}
	if len(status.ClientModelConfigs) == 0 {
		status.ClientModelConfigs = before.ClientModelConfigs
	}
	if len(status.GroupedModels) == 0 {
		status.GroupedModels = before.GroupedModels
	}
	return LSSandwichResult{
		Status:       status,
		QuotaSummary: summary,
		PlanType:     NormalizeAGYPlanType(status.PlanName, status.TierName, status.TierID),
	}, beforeID, nil
}

func (c *LSClient) GetUserStatus(ctx context.Context) (LSUserStatus, error) {
	return c.getUserStatus(ctx, false)
}

func (c *LSClient) getUserStatus(ctx context.Context, forceDiscover bool) (LSUserStatus, error) {
	raw, err := c.callWithForce(ctx, lsMethodGetUserStatus, map[string]any{}, forceDiscover)
	if err != nil {
		return LSUserStatus{}, err
	}
	var env struct {
		UserStatus *struct {
			Email      string `json:"email"`
			Name       string `json:"name"`
			PlanStatus *struct {
				PlanInfo *struct {
					PlanName    string `json:"planName"`
					TeamsTier   string `json:"teamsTier"`
					DisplayName string `json:"displayName"`
				} `json:"planInfo"`
			} `json:"planStatus"`
			UserTier *struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"userTier"`
			CascadeModelConfigData *struct {
				ClientModelConfigs []LSClientModelConfig     `json:"clientModelConfigs"`
				GroupedModels      map[string]LSGroupedModel `json:"groupedModels"`
			} `json:"cascadeModelConfigData"`
		} `json:"userStatus"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.UserStatus == nil {
		return LSUserStatus{}, ErrLSUnavailable
	}
	us := env.UserStatus
	var planName, tierName, tierID string
	if us.PlanStatus != nil && us.PlanStatus.PlanInfo != nil {
		planName = firstNonEmpty(us.PlanStatus.PlanInfo.DisplayName, us.PlanStatus.PlanInfo.PlanName, us.PlanStatus.PlanInfo.TeamsTier)
	}
	if us.UserTier != nil {
		tierName = firstNonEmpty(us.UserTier.Name, us.UserTier.ID)
		tierID = strings.TrimSpace(us.UserTier.ID)
	}
	var configs []LSClientModelConfig
	var grouped map[string]LSGroupedModel
	if us.CascadeModelConfigData != nil {
		configs = us.CascadeModelConfigData.ClientModelConfigs
		grouped = us.CascadeModelConfigData.GroupedModels
	}
	return LSUserStatus{
		Email:              strings.TrimSpace(us.Email),
		Name:               strings.TrimSpace(us.Name),
		PlanName:           strings.TrimSpace(planName),
		TierName:           strings.TrimSpace(tierName),
		TierID:             tierID,
		ClientModelConfigs: configs,
		GroupedModels:      grouped,
	}, nil
}

func (c *LSClient) RetrieveUserQuotaSummary(ctx context.Context, forceRefresh bool) (LSQuotaSummary, error) {
	raw, err := c.call(ctx, lsMethodRetrieveQuota, map[string]any{"forceRefresh": forceRefresh})
	if err != nil {
		return LSQuotaSummary{}, err
	}
	// 兼容顶层直接返回或嵌套在 {"response": ...} 中
	var wrapper struct {
		Response json.RawMessage `json:"response"`
		Groups   []LSQuotaGroup  `json:"groups"`
		Buckets  []LSQuotaBucket `json:"buckets"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return LSQuotaSummary{}, ErrLSUnavailable
	}
	if len(wrapper.Response) > 0 && wrapper.Response[0] == '{' {
		var inner LSQuotaSummary
		if err := json.Unmarshal(wrapper.Response, &inner); err == nil {
			return inner, nil
		}
	}
	return LSQuotaSummary{Groups: wrapper.Groups, Buckets: wrapper.Buckets}, nil
}

func (c *LSClient) call(ctx context.Context, method string, payload map[string]any) ([]byte, error) {
	return c.callWithForce(ctx, method, payload, false)
}

func (c *LSClient) callWithForce(ctx context.Context, method string, payload map[string]any, bypassNegative bool) ([]byte, error) {
	if c == nil {
		return nil, ErrLSUnavailable
	}
	// 严格白名单：禁止调用 GetAllCascadeTrajectories / GetCascadeTrajectory 等轨迹接口
	if method != lsMethodGetUserStatus && method != lsMethodRetrieveQuota {
		return nil, ErrLSMethodRejected
	}
	ep, err := c.ensureEndpoint(ctx, false, bypassNegative)
	if err != nil {
		return nil, err
	}
	raw, status, err := c.postOnce(ctx, ep, method, payload)
	if err == nil {
		return raw, nil
	}
	if errors.Is(err, ErrLSNonLoopback) || errors.Is(err, ErrLSRedirectBlocked) {
		return nil, err
	}
	// 网络错误或 401/403 时重发现一次端点后重试
	if status == 0 || status == http.StatusUnauthorized || status == http.StatusForbidden {
		newEP, discErr := c.ensureEndpoint(ctx, true, true)
		if discErr == nil && (newEP.BaseURL != ep.BaseURL || newEP.CSRFToken != ep.CSRFToken) {
			raw2, _, err2 := c.postOnce(ctx, newEP, method, payload)
			if err2 == nil {
				return raw2, nil
			}
			return nil, err2
		}
	}
	return nil, err
}

func (c *LSClient) nowFunc() time.Time {
	if c != nil && c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *LSClient) ensureEndpoint(ctx context.Context, rediscover, bypassNegative bool) (LSEndpoint, error) {
	for {
		c.mu.Lock()
		if !rediscover && c.endpoint != nil && c.endpoint.BaseURL != "" && c.endpoint.CSRFToken != "" {
			ep := *c.endpoint
			c.mu.Unlock()
			return ep, nil
		}
		if !rediscover && !bypassNegative && c.negativeErr != nil && c.negativeTTL > 0 && c.nowFunc().Sub(c.negativeAt) < c.negativeTTL {
			err := c.negativeErr
			c.mu.Unlock()
			return LSEndpoint{}, err
		}
		// singleflight 合并并发进程探测，避免离线或冷启动并发轮询拉起多份 ps/lsof/powershell
		if flight := c.discoverFlight; flight != nil {
			c.mu.Unlock()
			select {
			case <-flight.done:
				if flight.err == nil || (!rediscover && !bypassNegative) {
					return flight.endpoint, flight.err
				}
				continue
			case <-ctx.Done():
				return LSEndpoint{}, ctx.Err()
			}
		}
		if c.discoverer == nil {
			c.mu.Unlock()
			return LSEndpoint{}, ErrLSNotFound
		}
		if rediscover {
			c.endpoint = nil
		}
		if rediscover || bypassNegative {
			c.negativeErr = nil
		}
		flight := &endpointDiscoverFlight{done: make(chan struct{})}
		c.discoverFlight = flight
		c.mu.Unlock()

		// 使用有界探测上下文避免首位调用方取消影响并发等待者
		probeCtx, cancel := context.WithTimeout(context.Background(), lsCallTimeout)
		go func() {
			defer cancel()
			found, err := c.discoverer.Discover(probeCtx)
			if err == nil && !isStrictLoopbackURL(found.BaseURL) {
				err = ErrLSNonLoopback
				found = LSEndpoint{}
			}
			flight.endpoint = found
			flight.err = err
			c.mu.Lock()
			if err == nil {
				cp := found
				c.endpoint = &cp
				c.negativeErr = nil
				c.negativeAt = time.Time{}
			} else {
				c.endpoint = nil
				c.negativeErr = err
				c.negativeAt = c.nowFunc()
			}
			if c.discoverFlight == flight {
				c.discoverFlight = nil
			}
			c.mu.Unlock()
			close(flight.done)
		}()

		select {
		case <-flight.done:
			return flight.endpoint, flight.err
		case <-ctx.Done():
			return LSEndpoint{}, ctx.Err()
		}
	}
}

func (c *LSClient) postOnce(ctx context.Context, ep LSEndpoint, method string, payload map[string]any) ([]byte, int, error) {
	if !isStrictLoopbackURL(ep.BaseURL) {
		return nil, 0, ErrLSNonLoopback
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	callCtx, cancel := context.WithTimeout(ctx, lsCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(
		callCtx,
		http.MethodPost,
		strings.TrimRight(ep.BaseURL, "/")+lsServicePath+method,
		bytes.NewReader(bodyBytes),
	)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-codeium-csrf-token", ep.CSRFToken)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, ErrLSRedirectBlocked) {
			return nil, 0, ErrLSRedirectBlocked
		}
		return nil, 0, fmt.Errorf("%w: %v", ErrLSUnavailable, err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, lsMaxResponseBytes+1))
	if readErr != nil || int64(len(raw)) > lsMaxResponseBytes {
		return nil, resp.StatusCode, ErrLSUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 严禁把原始响应体或 CSRF token 放入错误信息
		return nil, resp.StatusCode, fmt.Errorf("%w: status %d", ErrLSUnavailable, resp.StatusCode)
	}
	return raw, resp.StatusCode, nil
}

// NormalizeAGYPlanType 将 Antigravity 上报的套餐/档位名映射为标准显示标签。
func NormalizeAGYPlanType(planName, tierName, tierID string) string {
	// 名称在两个 Ultra 档位中相同，先使用 LS 明确返回的档位 ID。
	switch strings.ToLower(strings.TrimSpace(tierID)) {
	case "g1-ultra-lite-tier":
		return "Google AI Ultra 5×"
	case "g1-ultra-tier":
		return "Google AI Ultra 20×"
	}
	combined := strings.ToLower(strings.TrimSpace(planName + " " + tierName))
	if combined == "" {
		return ""
	}
	switch {
	case strings.Contains(combined, "ultra"):
		if multiplier := agyUltraMultiplier.FindStringSubmatch(combined); len(multiplier) > 1 {
			return "Google AI Ultra " + multiplier[1] + "×"
		}
		return "Google AI Ultra"
	case strings.Contains(combined, "pro"):
		return "Google AI Pro"
	case strings.Contains(combined, "free") || strings.Contains(combined, "standard") || strings.Contains(combined, "basic"):
		return "Google AI Free"
	default:
		return sanitizeLabel(firstNonEmpty(tierName, planName), "")
	}
}
