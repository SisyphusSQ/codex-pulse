package grokprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var ErrAccountProtocol = errors.New("grok account protocol is unavailable")

const (
	maxAccountResponseBytes = 1 << 20
	defaultAccountCacheTTL  = 60 * time.Second
)

type AccountClientConfig struct {
	BaseURL     string
	HTTPClient  *http.Client
	TokenSource TokenSource
	CacheTTL    time.Duration
	Now         func() time.Time
}

type accountFlight struct {
	done     chan struct{}
	snapshot AccountSnapshot
	err      error
}

type AccountClient struct {
	baseURL     *url.URL
	httpClient  *http.Client
	tokenSource TokenSource
	cacheTTL    time.Duration
	now         func() time.Time

	mu          sync.Mutex
	cachedKey   string
	cachedValue AccountSnapshot
	cachedUntil time.Time
	flights     map[string]*accountFlight
}

func NewAccountClient(config AccountClientConfig) (*AccountClient, error) {
	parsed, err := url.Parse(config.BaseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") || config.HTTPClient == nil || config.TokenSource == nil {
		return nil, ErrAccountProtocol
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	httpClient := *config.HTTPClient
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cacheTTL := config.CacheTTL
	if cacheTTL == 0 {
		cacheTTL = defaultAccountCacheTTL
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	return &AccountClient{
		baseURL:     parsed,
		httpClient:  &httpClient,
		tokenSource: config.TokenSource,
		cacheTTL:    cacheTTL,
		now:         now,
		flights:     make(map[string]*accountFlight),
	}, nil
}

func (client *AccountClient) GetAccount(ctx context.Context) (AccountSnapshot, error) {
	if client == nil || ctx == nil {
		return AccountSnapshot{}, ErrAccountProtocol
	}
	if err := ctx.Err(); err != nil {
		return AccountSnapshot{}, err
	}
	credential, err := accessTokenFromSource(ctx, client.tokenSource)
	if err != nil {
		return AccountSnapshot{}, err
	}
	cacheKey := credential.UserID + "\x00" + credential.Token

	client.mu.Lock()
	now := client.now()
	if client.cacheTTL > 0 && client.cachedKey == cacheKey && now.Before(client.cachedUntil) {
		cached := client.cachedValue
		client.mu.Unlock()
		return cached, nil
	}
	if flight, ok := client.flights[cacheKey]; ok {
		client.mu.Unlock()
		select {
		case <-flight.done:
			return flight.snapshot, flight.err
		case <-ctx.Done():
			return AccountSnapshot{}, ctx.Err()
		}
	}
	flight := &accountFlight{done: make(chan struct{})}
	client.flights[cacheKey] = flight
	client.mu.Unlock()

	timeout := client.httpClient.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 15 * time.Second
	}
	go func() {
		reqCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		snapshot, fetchErr := client.fetchWithRefresh(reqCtx, credential)

		client.mu.Lock()
		flight.snapshot = snapshot
		flight.err = fetchErr
		if fetchErr == nil && client.cacheTTL > 0 {
			client.cachedKey = cacheKey
			client.cachedValue = snapshot
			client.cachedUntil = client.now().Add(client.cacheTTL)
		}
		delete(client.flights, cacheKey)
		close(flight.done)
		client.mu.Unlock()
	}()

	select {
	case <-flight.done:
		return flight.snapshot, flight.err
	case <-ctx.Done():
		return AccountSnapshot{}, ctx.Err()
	}
}

func (client *AccountClient) fetchWithRefresh(ctx context.Context, credential AccessToken) (AccountSnapshot, error) {
	account, err := client.getAccount(ctx, credential)
	if !errors.Is(err, ErrAuthExpired) {
		return account, err
	}
	refresher, ok := client.tokenSource.(refreshingTokenSource)
	if !ok {
		return AccountSnapshot{}, err
	}
	credential, err = refresher.RefreshAccessToken(ctx, credential.Token)
	if err != nil {
		return AccountSnapshot{}, err
	}
	return client.getAccount(ctx, credential)
}

func (client *AccountClient) getAccount(ctx context.Context, credential AccessToken) (AccountSnapshot, error) {
	target := *client.baseURL
	target.Path += "/user"
	query := target.Query()
	query.Set("include", "subscription")
	target.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return AccountSnapshot{}, fmt.Errorf("%w: create request", ErrAccountProtocol)
	}
	request.Header.Set("Authorization", "Bearer "+credential.Token)
	request.Header.Set("x-userid", credential.UserID)
	request.Header.Set("Accept", "application/json")
	response, err := client.httpClient.Do(request)
	if err != nil {
		return AccountSnapshot{}, fmt.Errorf("%w: request failed", ErrAccountProtocol)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return AccountSnapshot{}, ErrAuthExpired
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return AccountSnapshot{}, fmt.Errorf("%w: unexpected status", ErrAccountProtocol)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAccountResponseBytes+1))
	if err != nil {
		return AccountSnapshot{}, fmt.Errorf("%w: read response", ErrAccountProtocol)
	}
	if len(body) > maxAccountResponseBytes {
		return AccountSnapshot{}, fmt.Errorf("%w: response too large", ErrAccountProtocol)
	}
	var payload struct {
		Email            string `json:"email"`
		PrincipalType    string `json:"principalType"`
		SubscriptionTier string `json:"subscriptionTier"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return AccountSnapshot{}, fmt.Errorf("%w: decode response", ErrAccountProtocol)
	}
	account := AccountSnapshot{
		Email:         strings.TrimSpace(payload.Email),
		PrincipalType: strings.TrimSpace(payload.PrincipalType),
		Subscription:  normalizeLabel(payload.SubscriptionTier),
	}
	if account.Email == "" && account.Subscription == "" {
		return AccountSnapshot{}, fmt.Errorf("%w: identity missing", ErrAccountProtocol)
	}
	return account, nil
}

func accessTokenFromSource(ctx context.Context, source TokenSource) (AccessToken, error) {
	if contextual, ok := source.(contextualTokenSource); ok {
		return contextual.ReadAccessTokenContext(ctx)
	}
	return source.ReadAccessToken()
}
