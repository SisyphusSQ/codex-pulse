package agyprovider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// 子进程只访问临时目录，错误正文和账号展示名不得出现在采集结果中。
func fakeAGYCLI(t *testing.T, body string) *CLIQuotaClient {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "agy")
	const script = `#!/bin/sh
set -eu
[ "$AGY_CLI_DISABLE_AUTO_UPDATE" = true ]
case "$*" in
  "--help") echo '  usage   Show account quota usage' >&2 ;;
  "help login") echo '  --status   Check current authentication status' ;;
  "login --status"|"usage --json")
`
	if err := os.WriteFile(path, []byte(script+body+"\n  ;;\n  *) exit 17 ;;\nesac\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &CLIQuotaClient{path: path}
}

func TestCLIQuotaAccountSandwich(t *testing.T) {
	for _, tc := range []struct {
		name, after string
		wantErr     error
	}{
		{"same", "echo 'Signed in as agent@example.com (Other Name).'", nil},
		{"switched", "echo 'Signed in as second@example.com (Test Account).'", ErrAccountMismatch},
		{"signed out", "exit 1", ErrCLISignedOut},
		{"failed", "echo 'PRIVATE_ERROR' >&2; exit 2", ErrLSUnavailable},
		{"unrecognized", "echo 'PRIVATE_ERROR agent@example.com'", ErrLSUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeAGYCLI(t, `
    if [ "$1" = usage ]; then
      : > "$HOME/read"
      echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
        {"name":"Gemini Models","buckets":[
          {"id":"g1","window":"weekly","remaining_fraction":0,"reset_time":"2027-01-08T16:00:00Z"},
          {"id":"g2","window":"5h","remaining_fraction":0.75,"reset_time":"2027-01-01T21:00:00Z"}
        ]},
        {"name":"Third Party","buckets":[{"id":"c","window":"weekly","remaining_fraction":1}]}
      ]}}}'
    elif [ -f "$HOME/read" ]; then
      `+tc.after+`
    else
      echo 'Signed in as AGENT@Example.com (Test Account).'
    fi`)
			got, err := client.FetchAccountAndQuota(t.Context())
			if err != tc.wantErr {
				t.Fatalf("fetch error = %v, want %v", err, tc.wantErr)
			}
			if err != nil {
				if got.Status.Email != "" || len(got.QuotaSummary.Groups) != 0 {
					t.Fatal("failed identity check returned account or quota")
				}
				return
			}
			windows := NormalizeOfficialQuotaPools(got.QuotaSummary, nil, 0)
			if got.Status.Email != "agent@example.com" || got.Status.Name != "" || got.PlanType != "" ||
				len(windows) != 3 || windows[0].LimitID != AGYLimitGemini || windows[0].UsedPercent != 25 ||
				windows[1].UsedPercent != 100 || windows[1].ResetsAtMS == nil ||
				*windows[1].ResetsAtMS != time.Date(2027, 1, 8, 16, 0, 0, 0, time.UTC).UnixMilli() ||
				windows[2].LimitID != AGYLimitClaudeGPT || windows[2].ResetsAtMS != nil {
				t.Fatal("unexpected account, quota or reset time")
			}
		})
	}
}

func TestCLIQuotaRejectsUnsupportedCommandsAndUnavailableStatus(t *testing.T) {
	client := fakeAGYCLI(t, "exec /bin/sleep 10")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := client.GetUserStatus(ctx); err != ErrLSUnavailable || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v, context error = %v", err, ctx.Err())
	}
	const old = `#!/bin/sh
if [ "$1" = "--help" ]; then echo '  login  Sign in'; else : > "$HOME/prompt"; fi
`
	if err := os.WriteFile(client.path, []byte(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FetchAccountAndQuota(t.Context()); err != ErrLSUnavailable {
		t.Fatalf("legacy CLI error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(client.path), "prompt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy CLI received a command beyond help")
	}
}

func TestCLIQuotaUsesOnlyExplicitWindowsAndFractions(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"not JSON",
		`{"status":"ERROR","command":{"name":"usage","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini","buckets":[{"window":"weekly","reset_time":"2099-01-01T00:00:00Z"}]}]}}}`,
	} {
		if _, err := parseCLIQuota([]byte(raw)); err != ErrLSUnavailable {
			t.Fatalf("invalid usage error = %v", err)
		}
	}
	for _, win := range []string{"5h", "weekly"} {
		for pct := 0; pct <= 100; pct++ {
			raw := fmt.Sprintf(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini","buckets":[
				{"id":"weekly","window":"monthly","remaining_fraction":0.1},
				{"id":"bad","window":"5h","remaining_fraction":1.5},
				{"id":"bad","window":"weekly","remaining_fraction":0.1,"reset_time":"invalid"},
				{"id":"known","window":"%s","remaining_fraction":%.2f}
			]}]}}}`, win, float64(pct)/100)
			summary, err := parseCLIQuota([]byte(raw))
			windows := NormalizeOfficialQuotaPools(summary, nil, 0)
			if err != nil || len(windows) != 1 || windows[0].UsedPercent != int64(100-pct) ||
				(windows[0].WindowKind == "primary") != (win == "5h") {
				t.Fatalf("%s remaining=%d%% produced %+v err=%v", win, pct, windows, err)
			}
		}
	}
}
