package providerrefresh

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/cursorprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/grokprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
)

type stubProvider struct {
	result   ProviderResult
	started  chan struct{}
	release  chan struct{}
	calls    atomic.Int64
	delayErr error
}

func (stub *stubProvider) RefreshProvider(ctx context.Context, trigger string) ProviderResult {
	stub.calls.Add(1)
	if stub.started != nil {
		close(stub.started)
	}
	if stub.release != nil {
		select {
		case <-stub.release:
		case <-ctx.Done():
			return cancelledProvider(stub.result.Provider)
		}
	}
	if stub.delayErr != nil {
		return ProviderResult{Provider: stub.result.Provider, Status: StatusFailed, Components: stub.result.Components}
	}
	return stub.result
}

type recordingInvalidation struct {
	mu      sync.Mutex
	domains []core.InvalidationDomain
}

func (recorder *recordingInvalidation) Notify(_ context.Context, domain core.InvalidationDomain) error {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	recorder.domains = append(recorder.domains, domain)
	return nil
}

func TestOrchestratorReturnsStableProviderOrderAndPartialResults(t *testing.T) {
	t.Parallel()
	cursor := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Cursor, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCursorDashboard, Status: StatusRefreshed, Attempted: true}},
	}}
	grok := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Grok, Status: StatusSkippedNoCredentials,
		Components: []ComponentResult{{Component: ComponentGrokBilling, Status: StatusSkippedNoCredentials}},
	}}
	codex := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Codex, Status: StatusFailed,
		Components: []ComponentResult{{Component: ComponentCodexQuota, Status: StatusFailed, Attempted: true, ReasonCode: ReasonNetwork}},
	}}
	orchestrator, err := New(Config{Cursor: cursor, Grok: grok, Codex: codex})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := orchestrator.Refresh(context.Background(), TriggerManual)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if receipt.Trigger != TriggerManual || len(receipt.Providers) != 6 {
		t.Fatalf("receipt = %#v", receipt)
	}
	if receipt.Providers[0].Provider != agentprovider.Codex ||
		receipt.Providers[1].Provider != agentprovider.Cursor ||
		receipt.Providers[2].Provider != agentprovider.Grok ||
		receipt.Providers[3].Provider != agentprovider.DSH ||
		receipt.Providers[4].Provider != agentprovider.AGY ||
		receipt.Providers[5].Provider != agentprovider.OpenCode {
		t.Fatalf("provider order = %#v", receipt.Providers)
	}
	if receipt.Providers[0].Status != StatusFailed ||
		receipt.Providers[1].Status != StatusRefreshed ||
		receipt.Providers[2].Status != StatusSkippedNoCredentials ||
		receipt.Providers[4].Status != StatusSkippedUnavailable {
		t.Fatalf("partial statuses = %#v", receipt.Providers)
	}
}

func TestOrchestratorDoesNotCancelSiblingsOnFailure(t *testing.T) {
	t.Parallel()
	codexStarted := make(chan struct{})
	cursorStarted := make(chan struct{})
	grokStarted := make(chan struct{})
	release := make(chan struct{})
	codex := &stubProvider{
		result: ProviderResult{Provider: agentprovider.Codex, Status: StatusFailed,
			Components: []ComponentResult{{Component: ComponentCodexQuota, Status: StatusFailed}}},
		started: codexStarted,
		release: release,
	}
	cursor := &stubProvider{
		result: ProviderResult{
			Provider: agentprovider.Cursor, Status: StatusRefreshed,
			Components: []ComponentResult{{Component: ComponentCursorLocal, Status: StatusRefreshed, Attempted: true}},
		},
		started: cursorStarted,
	}
	grok := &stubProvider{
		result: ProviderResult{
			Provider: agentprovider.Grok, Status: StatusRefreshed,
			Components: []ComponentResult{{Component: ComponentGrokLocal, Status: StatusRefreshed, Attempted: true}},
		},
		started: grokStarted,
	}
	orchestrator, err := New(Config{Codex: codex, Cursor: cursor, Grok: grok})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan Receipt, 1)
	go func() {
		receipt, _ := orchestrator.Refresh(context.Background(), TriggerScheduled)
		done <- receipt
	}()
	<-codexStarted
	for name, siblingStarted := range map[string]<-chan struct{}{
		agentprovider.Cursor: cursorStarted,
		agentprovider.Grok:   grokStarted,
	} {
		select {
		case <-siblingStarted:
		case <-time.After(time.Second):
			close(release)
			t.Fatalf("%s provider was not started while Codex was blocked", name)
		}
	}
	close(release)
	receipt := <-done
	if receipt.Providers[1].Status != StatusRefreshed || receipt.Providers[2].Status != StatusRefreshed {
		t.Fatalf("sibling results = %#v", receipt.Providers)
	}
}

func TestOrchestratorMergesOverlappingRefresh(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	cursor := &stubProvider{
		result: ProviderResult{Provider: agentprovider.Cursor, Status: StatusRefreshed,
			Components: []ComponentResult{{Component: ComponentCursorLocal, Status: StatusRefreshed, Attempted: true}}},
		started: started,
		release: release,
	}
	orchestrator, err := New(Config{
		Cursor: cursor,
		Grok:   &stubProvider{result: UnavailableProvider(agentprovider.Grok, ComponentGrokLocal, ComponentGrokBilling)},
		Codex:  &stubProvider{result: UnavailableProvider(agentprovider.Codex, ComponentCodexLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan struct{})
	go func() {
		_, _ = orchestrator.Refresh(context.Background(), TriggerScheduled)
		close(firstDone)
	}()
	<-started
	secondDone := make(chan Receipt, 1)
	go func() {
		receipt, _ := orchestrator.Refresh(context.Background(), TriggerForeground)
		secondDone <- receipt
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	<-firstDone
	<-secondDone
	if cursor.calls.Load() != 1 {
		t.Fatalf("overlapping refreshes = %d, want 1", cursor.calls.Load())
	}
}

func TestBindCodexReplacesStoppedWorkerAdapter(t *testing.T) {
	t.Parallel()
	first := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Codex, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCodexLocal, Status: StatusRefreshed}},
	}}
	second := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Codex, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCodexLocal, Status: StatusRefreshed}},
	}}
	orchestrator, err := New(Config{
		Codex:  first,
		Cursor: &stubProvider{result: UnavailableProvider(agentprovider.Cursor, ComponentCursorLocal)},
		Grok:   &stubProvider{result: UnavailableProvider(agentprovider.Grok, ComponentGrokLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}
	orchestrator.BindCodex(second)
	if _, err := orchestrator.Refresh(context.Background(), TriggerManual); err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if first.calls.Load() != 0 || second.calls.Load() != 1 {
		t.Fatalf("Codex adapters first=%d second=%d, want replacement only",
			first.calls.Load(), second.calls.Load())
	}
}

func TestOrchestratorCoalescesInvalidation(t *testing.T) {
	t.Parallel()
	invalidation := &recordingInvalidation{}
	orchestrator, err := New(Config{
		Invalidation: invalidation,
		Codex: &stubProvider{result: ProviderResult{
			Provider: agentprovider.Codex, Status: StatusRefreshed,
			Components: []ComponentResult{
				{Component: ComponentCodexLocal, Status: StatusRefreshed, Attempted: true},
				{Component: ComponentCodexQuota, Status: StatusRefreshed, Attempted: true},
			},
		}},
		Cursor: &stubProvider{result: ProviderResult{
			Provider: agentprovider.Cursor, Status: StatusRefreshed,
			Components: []ComponentResult{{Component: ComponentCursorDashboard, Status: StatusRefreshed, Attempted: true}},
		}},
		Grok: &stubProvider{result: ProviderResult{
			Provider: agentprovider.Grok, Status: StatusNotDue,
			Components: []ComponentResult{{Component: ComponentGrokBilling, Status: StatusNotDue}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Refresh(context.Background(), TriggerForeground); err != nil {
		t.Fatal(err)
	}
	invalidation.mu.Lock()
	defer invalidation.mu.Unlock()
	if len(invalidation.domains) != 2 ||
		invalidation.domains[0] != core.InvalidationIndex ||
		invalidation.domains[1] != core.InvalidationQuotaCursor {
		t.Fatalf("invalidations = %#v, want index+quota_cursor", invalidation.domains)
	}
}

func TestClassifyDoesNotConfuseSkipAndFailure(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		err       error
		attempted bool
		want      string
	}{
		{name: "not due", want: StatusNotDue},
		{name: "no cursor creds", err: cursorprovider.ErrDesktopAuthUnavailable, want: StatusSkippedNoCredentials},
		{name: "expired local token", err: grokprovider.ErrAuthExpired, want: StatusSkippedNoCredentials},
		{name: "remote reject", err: cursorprovider.ErrDashboardAuthRejected, attempted: true, want: StatusFailed},
		{name: "disabled via collector", want: StatusNotDue},
	}
	for _, testCase := range cases {
		got := ClassifyOnlineError(testCase.err, testCase.attempted)
		if got.Status != testCase.want {
			t.Fatalf("%s status = %s, want %s", testCase.name, got.Status, testCase.want)
		}
	}
	disabled := ComponentResult{Status: StatusSkippedDisabled, ReasonCode: ReasonDisabled}
	if disabled.Status == StatusFailed || disabled.Status == StatusSkippedNoCredentials {
		t.Fatal("disabled must stay distinct")
	}
}

type countingRoundTripper struct {
	calls atomic.Int64
}

func (tripper *countingRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	tripper.calls.Add(1)
	return nil, errors.New("http client must not be called")
}

func TestMissingCredentialsDoNotCallHTTP(t *testing.T) {
	t.Parallel()
	transport := &countingRoundTripper{}
	client := &http.Client{Transport: transport, Timeout: time.Second}
	cursorClient, err := cursorprovider.NewDashboardClient(cursorprovider.DashboardClientConfig{
		BaseURL:     "https://api2.cursor.sh",
		HTTPClient:  client,
		TokenSource: failingTokenSource{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursorClient.GetCurrentPeriodUsage(context.Background()); !errors.Is(err, cursorprovider.ErrDesktopAuthUnavailable) {
		t.Fatalf("GetCurrentPeriodUsage() error = %v", err)
	}
	grokClient, err := grokprovider.NewBillingClient(grokprovider.BillingClientConfig{
		BaseURL: "https://cli-chat-proxy.grok.com/v1", HTTPClient: client,
		TokenSource: failingGrokTokenSource{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grokClient.GetCredits(context.Background()); !errors.Is(err, grokprovider.ErrAuthUnavailable) {
		t.Fatalf("GetCredits() error = %v", err)
	}
	if transport.calls.Load() != 0 {
		t.Fatalf("HTTP calls = %d, want 0", transport.calls.Load())
	}
}

type failingTokenSource struct{}

func (failingTokenSource) ReadAccessToken(context.Context) (cursorprovider.DesktopAccessToken, error) {
	return cursorprovider.DesktopAccessToken{}, cursorprovider.ErrDesktopAuthUnavailable
}

type failingGrokTokenSource struct{}

func (failingGrokTokenSource) ReadAccessToken() (grokprovider.AccessToken, error) {
	return grokprovider.AccessToken{}, grokprovider.ErrAuthUnavailable
}

func TestInvalidTriggerReturnsValidation(t *testing.T) {
	t.Parallel()
	orchestrator, err := New(Config{
		Cursor: &stubProvider{result: UnavailableProvider(agentprovider.Cursor, ComponentCursorLocal)},
		Grok:   &stubProvider{result: UnavailableProvider(agentprovider.Grok, ComponentGrokLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.Refresh(context.Background(), "all"); err == nil {
		t.Fatal("unknown trigger must fail closed")
	}
}

type orchestratorPreferences struct {
	snapshot preferences.Snapshot
}

func (store orchestratorPreferences) LoadPreferences(context.Context) (preferences.Snapshot, error) {
	return store.snapshot, nil
}

func availableProbe(_ context.Context) providercontrol.ProbeResult {
	return providercontrol.ProbeResult{
		State: providercontrol.DiscoveryAvailable, ReasonCode: providercontrol.ReasonAvailable,
	}
}

func TestOrchestratorSkipsDisabledProviderWithoutCallingAdapter(t *testing.T) {
	t.Parallel()
	cursor := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Cursor, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCursorLocal, Status: StatusRefreshed, Attempted: true}},
	}}
	grok := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Grok, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentGrokLocal, Status: StatusRefreshed, Attempted: true}},
	}}
	codex := &stubProvider{result: ProviderResult{
		Provider: agentprovider.Codex, Status: StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCodexLocal, Status: StatusRefreshed, Attempted: true}},
	}}
	agy := &stubProvider{result: ProviderResult{
		Provider: agentprovider.AGY, Status: StatusRefreshed,
		Components: []ComponentResult{
			{Component: ComponentAGYLocal, Status: StatusRefreshed, Attempted: true},
			{Component: ComponentAGYQuota, Status: StatusRefreshed, Attempted: true},
		},
	}}
	prefs := orchestratorPreferences{snapshot: preferences.Snapshot{
		SchemaVersion: preferences.CurrentPreferencesSchemaVersion,
		Revision:      1,
		Onboarding:    preferences.OnboardingPreferences{Version: preferences.CurrentOnboardingVersion, Completed: true},
		Providers: preferences.ProviderPreferences{
			Codex:  preferences.ProviderPreference{Intent: preferences.ProviderIntentAuto},
			Cursor: preferences.ProviderPreference{Intent: preferences.ProviderIntentDisabled},
			Grok:   preferences.ProviderPreference{Intent: preferences.ProviderIntentAuto},
			DSH:    preferences.ProviderPreference{Intent: preferences.ProviderIntentAuto},
			AGY:    preferences.ProviderPreference{Intent: preferences.ProviderIntentDisabled},
		},
		Online:  preferences.DefaultOnlinePreferences(),
		Refresh: preferences.DefaultRefreshPreferences(),
		Updates: preferences.DefaultUpdatePreferences(),
		UI:      preferences.DefaultUIPreferences(),
	}}
	controller, err := providercontrol.NewController(prefs, providercontrol.ProbeSet{
		Codex: func(context.Context, *preferences.CodexHomePreferences) providercontrol.ProbeResult {
			return availableProbe(context.Background())
		},
		Cursor: availableProbe,
		Grok:   availableProbe,
		AGY:    availableProbe,
	})
	if err != nil {
		t.Fatalf("NewController() error = %v", err)
	}
	if _, err := controller.RefreshDiscovery(context.Background(), TriggerStartup); err != nil {
		t.Fatalf("RefreshDiscovery() error = %v", err)
	}
	orchestrator, err := New(Config{
		Codex: codex, Cursor: cursor, Grok: grok, AGY: agy, Controller: controller,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := orchestrator.Refresh(context.Background(), TriggerManual)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if cursor.calls.Load() != 0 || agy.calls.Load() != 0 {
		t.Fatalf("disabled adapter calls cursor=%d agy=%d, want 0/0", cursor.calls.Load(), agy.calls.Load())
	}
	if grok.calls.Load() != 1 || codex.calls.Load() != 1 {
		t.Fatalf("sibling adapter calls cursor=%d grok=%d codex=%d", cursor.calls.Load(), grok.calls.Load(), codex.calls.Load())
	}
	if len(receipt.Providers) != 6 ||
		receipt.Providers[1].Provider != agentprovider.Cursor ||
		receipt.Providers[1].Status != StatusSkippedDisabled ||
		receipt.Providers[4].Provider != agentprovider.AGY ||
		receipt.Providers[4].Status != StatusSkippedDisabled {
		t.Fatalf("receipt = %#v", receipt)
	}
}

func TestOrchestratorAGYOnlineQuotaNotifiesAGYQuotaDomain(t *testing.T) {
	t.Parallel()
	if got := domainFor(agentprovider.AGY, ComponentAGYQuota); got != core.InvalidationQuotaAGY {
		t.Fatalf("domainFor(agy, online_quota) = %q, want %q", got, core.InvalidationQuotaAGY)
	}
	if got := domainFor(agentprovider.Codex, ComponentCodexQuota); got != core.InvalidationQuotaCodex {
		t.Fatalf("domainFor(codex, online_quota) = %q, want %q", got, core.InvalidationQuotaCodex)
	}
}

type triggerAwareProvider struct {
	mu           sync.Mutex
	triggers     []string
	firstStarted chan struct{}
	firstRelease chan struct{}
	once         sync.Once
}

func (p *triggerAwareProvider) RefreshProvider(ctx context.Context, trigger string) ProviderResult {
	p.mu.Lock()
	p.triggers = append(p.triggers, trigger)
	p.mu.Unlock()
	if trigger == TriggerScheduled {
		p.once.Do(func() {
			if p.firstStarted != nil {
				close(p.firstStarted)
			}
		})
		if p.firstRelease != nil {
			select {
			case <-p.firstRelease:
			case <-ctx.Done():
				return cancelledProvider(agentprovider.Cursor)
			}
		}
		return ProviderResult{
			Provider:   agentprovider.Cursor,
			Status:     StatusNotDue,
			Components: []ComponentResult{{Component: ComponentCursorDashboard, Status: StatusNotDue, ReasonCode: ReasonNotDue}},
		}
	}
	return ProviderResult{
		Provider:   agentprovider.Cursor,
		Status:     StatusRefreshed,
		Components: []ComponentResult{{Component: ComponentCursorDashboard, Status: StatusRefreshed, Attempted: true}},
	}
}

func TestOrchestratorManualFollowsUpNonInteractiveFlight(t *testing.T) {
	t.Parallel()

	cursor := &triggerAwareProvider{
		firstStarted: make(chan struct{}),
		firstRelease: make(chan struct{}),
	}
	orchestrator, err := New(Config{
		Cursor: cursor,
		Grok:   &stubProvider{result: UnavailableProvider(agentprovider.Grok, ComponentGrokLocal, ComponentGrokBilling)},
		Codex:  &stubProvider{result: UnavailableProvider(agentprovider.Codex, ComponentCodexLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}

	bgDone := make(chan Receipt, 1)
	go func() {
		receipt, _ := orchestrator.Refresh(context.Background(), TriggerScheduled)
		bgDone <- receipt
	}()
	<-cursor.firstStarted

	manualDone := make(chan Receipt, 1)
	go func() {
		receipt, _ := orchestrator.Refresh(context.Background(), TriggerManual)
		manualDone <- receipt
	}()

	time.Sleep(20 * time.Millisecond)
	close(cursor.firstRelease)

	bgReceipt := <-bgDone
	manualReceipt := <-manualDone

	if bgReceipt.Providers[1].Status != StatusNotDue {
		t.Fatalf("background receipt cursor status = %q, want %q", bgReceipt.Providers[1].Status, StatusNotDue)
	}
	if manualReceipt.Trigger != TriggerManual || manualReceipt.Providers[1].Status != StatusRefreshed {
		t.Fatalf("manual receipt = %#v, want TriggerManual with Cursor StatusRefreshed", manualReceipt)
	}
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if len(cursor.triggers) != 2 || cursor.triggers[0] != TriggerScheduled || cursor.triggers[1] != TriggerManual {
		t.Fatalf("triggers = %v, want [scheduled manual]", cursor.triggers)
	}
}

func TestOrchestratorLeaderCancelDoesNotAbortFollower(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	cursor := &stubProvider{
		result: ProviderResult{
			Provider:   agentprovider.Cursor,
			Status:     StatusRefreshed,
			Components: []ComponentResult{{Component: ComponentCursorLocal, Status: StatusRefreshed, Attempted: true}},
		},
		started: started,
		release: release,
	}
	orchestrator, err := New(Config{
		Cursor: cursor,
		Grok:   &stubProvider{result: UnavailableProvider(agentprovider.Grok, ComponentGrokLocal)},
		Codex:  &stubProvider{result: UnavailableProvider(agentprovider.Codex, ComponentCodexLocal)},
	})
	if err != nil {
		t.Fatal(err)
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	go func() {
		_, err := orchestrator.Refresh(leaderCtx, TriggerManual)
		leaderErr <- err
	}()
	<-started

	followerResult := make(chan struct {
		receipt Receipt
		err     error
	}, 1)
	go func() {
		r, e := orchestrator.Refresh(context.Background(), TriggerManual)
		followerResult <- struct {
			receipt Receipt
			err     error
		}{r, e}
	}()

	time.Sleep(20 * time.Millisecond)
	// Leader 取消后不应中断仍在等待的 follower
	cancelLeader()
	if err := <-leaderErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader err = %v, want context.Canceled", err)
	}

	close(release)
	res := <-followerResult
	if res.err != nil || res.receipt.Providers[1].Status != StatusRefreshed {
		t.Fatalf("follower result = %#v, err=%v, want StatusRefreshed", res.receipt, res.err)
	}
	if cursor.calls.Load() != 1 {
		t.Fatalf("cursor calls = %d, want 1", cursor.calls.Load())
	}
}

func TestRefreshAfterLastWaiterCancelsGetsFreshExecution(t *testing.T) {
	ctx := context.Background()
	provider := &stubProvider{result: UnavailableProvider(agentprovider.Cursor, ComponentCursorLocal)}
	o, err := New(Config{Cursor: provider, Grok: provider, Codex: provider})
	if err != nil {
		t.Fatal(err)
	}
	// The last waiter detached; its canceled worker is finishing adapter cleanup.
	old := &refreshFlight{done: make(chan struct{}), interactive: true, err: context.Canceled}
	o.flight = old
	arrived := make(chan struct{})
	waitCtx := &signalWaitContext{Context: ctx, arrived: arrived}
	result := make(chan error, 1)
	go func() {
		_, err := o.Refresh(waitCtx, TriggerManual)
		result <- err
	}()
	<-arrived
	o.mu.Lock()
	o.flight = nil
	o.mu.Unlock()
	close(old.done)
	if err := <-result; err != nil || provider.calls.Load() != 3 {
		t.Fatalf("new refresh inherited detached flight: err=%v calls=%d", err, provider.calls.Load())
	}
}

type signalWaitContext struct {
	context.Context
	arrived chan struct{}
	once    sync.Once
}

func (c *signalWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.arrived) })
	return c.Context.Done()
}
