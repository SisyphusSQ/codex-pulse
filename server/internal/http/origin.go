package http

import (
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/server/config"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func parseRemoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return strings.TrimSpace(remoteAddr)
	}
	return strings.TrimSpace(host)
}

func isTrustedProxy(ip net.IP, trusted []string) bool {
	if ip == nil {
		return false
	}
	for _, proxy := range trusted {
		if _, prefix, err := net.ParseCIDR(proxy); err == nil {
			if prefix.Contains(ip) {
				return true
			}
			continue
		}
		if single := net.ParseIP(proxy); single != nil && single.Equal(ip) {
			return true
		}
	}
	return false
}

// clientIP 仅在直接对端命中 TrustedProxies 时从 X-Forwarded-For 右侧跳过可信代理取真实客户端 IP。
func clientIP(r *http.Request, cfg config.Config) string {
	remote := parseRemoteHost(r.RemoteAddr)
	ip := net.ParseIP(remote)
	if ip == nil || !isTrustedProxy(ip, cfg.Server.TrustedProxies) {
		if ip != nil {
			return ip.String()
		}
		return remote
	}
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for part := range strings.SplitSeq(header, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				hops = append(hops, trimmed)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		hop := net.ParseIP(hops[i])
		if hop == nil {
			break
		}
		if isTrustedProxy(hop, cfg.Server.TrustedProxies) {
			continue
		}
		return hop.String()
	}
	return ip.String()
}

// RequestOrigin 只从真实 TLS 或明确可信代理确定入口，普通 forwarded header 无效。
func RequestOrigin(r *http.Request, cfg config.Config) (string, error) {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && isTrustedProxy(net.ParseIP(remote), cfg.Server.TrustedProxies) {
		if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
			if proto != "http" && proto != "https" {
				return "", utils.ErrForbidden
			}
			scheme = proto
		}
		if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
			host = forwarded
		}
	}
	if strings.ContainsAny(host, ",\r\n/\\") || (scheme == "http" && !cfg.Server.AllowHTTP) {
		return "", utils.ErrForbidden
	}
	origin := scheme + "://" + host
	if !slices.Contains(cfg.Server.Origins, origin) {
		return "", utils.ErrForbidden
	}
	return origin, nil
}
