package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

func (a *App) check(ctx context.Context) checkResult {
	start := time.Now()
	// fresh transport each time so no stale connection survives a network change
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyFromEnvironment},
		Timeout:   a.cfg.CheckTimeout.Duration,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	fail := func(status int, reason string, portal bool) checkResult {
		return checkResult{Status: status, Latency: time.Since(start), Reason: reason, Portal: portal}
	}

	req, err := http.NewRequestWithContext(ctx, "GET", a.cfg.CheckURL, nil)
	if err != nil {
		return fail(0, "bad request: "+err.Error(), false)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(0, "request error: "+err.Error(), false)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fail(resp.StatusCode, "redirected to "+resp.Header.Get("Location")+" (likely captive portal)", true)
	}
	if resp.StatusCode != 200 {
		return fail(resp.StatusCode, fmt.Sprintf("unexpected HTTP status %d", resp.StatusCode), false)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	ip := strings.TrimSpace(string(b))
	// a captive portal returns HTML, not an IP address
	if net.ParseIP(ip) == nil {
		snippet := ip
		if len(snippet) > 60 {
			snippet = snippet[:60]
		}
		return fail(resp.StatusCode, fmt.Sprintf("body is not an IP (likely captive portal): %q", snippet), true)
	}
	return checkResult{OK: true, IP: ip, Status: resp.StatusCode, Latency: time.Since(start)}
}

// stopOnPortal: return early as soon as a captive portal response is seen,
// so the caller can run the login script without waiting out the full duration
func (a *App) waitOnline(ctx context.Context, d time.Duration, stopOnPortal bool) (string, bool) {
	l := lg("wait")
	l.Info("waiting for connectivity", "network", label(a.network), "max_wait", d)
	start := time.Now()
	deadline := start.Add(d)
	attempt := 0
	for {
		if ctx.Err() != nil {
			l.Info("wait aborted, shutting down")
			return "", false
		}
		attempt++
		res := a.check(ctx)
		if res.OK {
			l.Info("connectivity confirmed", "attempt", attempt, "ip", res.IP,
				"latency", rd(res.Latency), "waited", rd(time.Since(start)))
			return res.IP, true
		}
		if ctx.Err() != nil {
			l.Info("wait aborted, shutting down")
			return "", false
		}
		l.Debug("still offline", "attempt", attempt, "reason", res.Reason, "latency", rd(res.Latency))
		if stopOnPortal && res.Portal {
			l.Info("captive portal detected, not waiting any longer", "reason", res.Reason)
			return "", false
		}
		if time.Now().After(deadline) {
			l.Warn("gave up waiting for connectivity", "attempts", attempt, "waited", rd(time.Since(start)))
			return "", false
		}
		select {
		case <-ctx.Done():
			return "", false
		case <-time.After(2 * time.Second):
		}
	}
}
