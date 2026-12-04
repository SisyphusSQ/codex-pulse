package http

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/server/config"
)

func TestForwardedOriginRequiresTrustedProxy(t *testing.T) {
	cfg, err := config.Load("../../config/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.AllowHTTP = false
	cfg.Server.Origins = []string{"https://pulse.example.com"}
	r := httptest.NewRequest("GET", "http://internal.local/api/v1/session", nil)
	r.RemoteAddr = "127.0.0.1:10000"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "pulse.example.com")
	if _, err := RequestOrigin(r, cfg); err == nil {
		t.Fatal("untrusted proxy changed origin")
	}
	cfg.Server.TrustedProxies = []string{"127.0.0.1/32"}
	if origin, err := RequestOrigin(r, cfg); err != nil || origin != cfg.Server.Origins[0] {
		t.Fatalf("trusted origin=%s err=%v", origin, err)
	}
	r.Header.Set("X-Forwarded-Proto", "https,http")
	if _, err := RequestOrigin(r, cfg); err == nil {
		t.Fatal("ambiguous protocol accepted")
	}
}

func TestClientIPSkipsTrustedProxiesFromRight(t *testing.T) {
	cfg, err := config.Load("../../config/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	// 非可信代理忽略 X-Forwarded-For。
	r := httptest.NewRequest("POST", "http://internal.local/api/v1/pairing/complete", nil)
	r.RemoteAddr = "203.0.113.10:5555"
	r.Header.Set("X-Forwarded-For", "198.51.100.1")
	if got := clientIP(r, cfg); got != "203.0.113.10" {
		t.Fatalf("untrusted proxy used XFF: got %s", got)
	}

	// 单跳与多跳可信反代：从右向左跳过可信代理，防左侧伪造。
	cfg.Server.TrustedProxies = []string{"10.0.0.0/8", "127.0.0.1/32"}
	r.RemoteAddr = "10.0.0.1:443"
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7, 10.0.0.2")
	if got := clientIP(r, cfg); got != "198.51.100.7" {
		t.Fatalf("expected 198.51.100.7 after skipping trusted hops from right, got %s", got)
	}

	// XFF 全部为可信代理时回退到 RemoteAddr 主机。
	r.Header.Set("X-Forwarded-For", "10.0.0.9, 127.0.0.1")
	if got := clientIP(r, cfg); got != "10.0.0.1" {
		t.Fatalf("all-trusted XFF should fall back to RemoteAddr host, got %s", got)
	}
}

func TestPairingAttemptsAreBoundedAndExpire(t *testing.T) {
	limiter := newPairingLimiter()
	now := time.Now()
	for range 30 {
		if !limiter.Allow("127.0.0.1:1234", now) {
			t.Fatal("premature rate limit")
		}
	}
	if limiter.Allow("127.0.0.1:5678", now) {
		t.Fatal("changing source port evaded limit")
	}
	if !limiter.Allow("127.0.0.1:5678", now.Add(time.Minute)) {
		t.Fatal("limit did not expire")
	}
}

func TestPairingLimiterEvictsOldestAtCapacityInsteadOfFailClosed(t *testing.T) {
	limiter := newPairingLimiter()
	base := time.Unix(10000, 0)
	// 先把 198.51.100.1 打满 30 次（最晚过期，应保留在表内继续被限流）。
	for range 30 {
		if !limiter.Allow("198.51.100.1", base.Add(30*time.Second)) {
			t.Fatal("unexpected limit during fill")
		}
	}
	// 填满剩余 2047 个槽位，使用较早时间戳。
	for i := range 2047 {
		ip := fmt.Sprintf("10.%d.%d.%d", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
		if !limiter.Allow(ip, base.Add(time.Duration(i)*time.Millisecond)) {
			t.Fatalf("failed filling slot %d", i)
		}
	}
	if len(limiter.attempts) != 2048 {
		t.Fatalf("expected 2048 active keys, got %d", len(limiter.attempts))
	}
	// 第 2049 个新 IP 应触发淘汰最旧条目而非全局 fail-closed。
	if !limiter.Allow("203.0.113.99", base.Add(31*time.Second)) {
		t.Fatal("new IP was globally fail-closed at capacity")
	}
	if len(limiter.attempts) > 2048 {
		t.Fatalf("capacity exceeded: %d", len(limiter.attempts))
	}
	// 已满配额的 198.51.100.1 仍受限流。
	if limiter.Allow("198.51.100.1", base.Add(31*time.Second)) {
		t.Fatal("rate-limited IP bypassed limit after capacity eviction")
	}
}
