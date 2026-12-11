package main

import (
	"context"
	"fmt"
	"time"
)

func (a *App) tick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	tickStart := time.Now()
	a.seq++
	l := lg("tick").With("n", a.seq)

	// 1. what are we connected to
	cur, typ, err := a.activeNetwork(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		l.Error("could not read active network, assuming unchanged", "err", err)
		cur, typ = a.network, a.netType
	}
	switch {
	case !a.started:
		a.network, a.netType = cur, typ
		a.started = true
		l.Info("initial network", "network", label(cur), "type", label(typ))
	case cur != a.network:
		l.Warn("network change detected", "from", label(a.network), "to", label(cur))
		a.markChange()
		a.network, a.netType = cur, typ
	default:
		a.netType = typ
		l.Debug("network unchanged", "network", label(cur))
	}

	// 2. list every visible network
	scan, serr := a.scanWifi(ctx, a.cfg.WifiRescan)
	if serr != nil {
		if ctx.Err() != nil {
			return
		}
		l.Warn("wifi scan failed, skipping network listing and upgrade check", "err", serr)
		scan = nil
	} else {
		a.ssid = a.network
		if a.netType == "wifi" {
			for _, s := range scan {
				if s.InUse {
					a.ssid = s.SSID
				}
			}
		}
		a.logScan(scan, a.ssid)
	}
	if a.netType != "wifi" && serr != nil {
		a.ssid = a.network
	}

	// 3. connectivity check
	l.Debug("running connectivity check", "url", a.cfg.CheckURL, "timeout", a.cfg.CheckTimeout.Duration)
	res := a.check(ctx)
	if ctx.Err() != nil {
		return // cancelled mid-check, don't count it as a failure
	}

	if res.OK {
		a.okChecks++
		l.Debug("check ok", "network", label(a.network), "ip", res.IP, "status", res.Status,
			"latency", rd(res.Latency), "ok", a.okChecks, "failed", a.failChecks)
	} else {
		a.failChecks++
		a.failStreak++
		if a.downSince.IsZero() {
			a.downSince = time.Now()
		}
		l.Warn("check failed", "network", label(a.network), "reason", res.Reason, "status", res.Status,
			"latency", rd(res.Latency), "streak", a.failStreak, "ok", a.okChecks, "failed", a.failChecks)
	}

	// 4. recover if offline
	ip, ok := res.IP, res.OK
	recovered := false
	if !ok {
		ip, ok = a.recover(ctx)
		recovered = true
	}
	if ctx.Err() != nil {
		return
	}
	if !ok {
		l.Warn("still offline after recovery attempt", "down_for", rd(time.Since(a.downSince)),
			"next_check_in", a.cfg.CheckInterval.Duration)
		return
	}

	if !a.downSince.IsZero() {
		l.Info("internet restored", "network", label(a.network), "ip", ip,
			"downtime", rd(time.Since(a.downSince)), "failed_checks", a.failStreak)
		a.downSince = time.Time{}
		a.failStreak = 0
	}

	// 5. switch to a better approved network if one is in range
	if !recovered {
		ip, ok = a.tryUpgrade(ctx, scan, ip)
		if ctx.Err() != nil {
			return
		}
		if !ok {
			l.Warn("offline after upgrade attempt, recovery will run on the next check")
			return
		}
	}

	// 6. notify
	changed := a.dirty
	from := a.from

	switch {
	case !a.bootNotified:
		e := embed{
			Title: "🟢 osprey started",
			Color: colorGreen,
			Fields: []embedField{
				{"Host", a.hostname, true},
				{"Network", label(a.network), true},
				{"Public IP", ip, true},
			},
		}
		a.notify(ctx, e)
		a.bootNotified = true
	case changed && from != a.network:
		a.notify(ctx, embed{
			Title:       "🔀 Network changed",
			Description: fmt.Sprintf("**%s** → **%s**", label(from), label(a.network)),
			Color:       colorBlue,
			Fields: []embedField{
				{"Host", a.hostname, true},
				{"Public IP", ip, true},
			},
		})
	case changed:
		l.Info("ended up on the same network as before, no notification", "network", label(a.network))
	}
	if changed {
		a.dirty = false
		l.Info("network change handled", "from", label(from), "to", label(a.network))
	}

	l.Debug("tick complete", "dur", rd(time.Since(tickStart)), "next_check_in", a.cfg.CheckInterval.Duration)
}
