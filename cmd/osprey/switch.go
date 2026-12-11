package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// after connecting: wait for internet, run the captive script if the network has one
func (a *App) bringOnline(ctx context.Context, n Network) (string, bool) {
	l := lg("switch").With("ssid", n.SSID)
	hasScript := n.CaptiveScript != ""
	if ip, ok := a.waitOnline(ctx, 8*time.Second, hasScript); ok {
		return ip, true
	}
	if ctx.Err() != nil {
		return "", false
	}
	if hasScript {
		l.Info("no internet after connect, network has a captive script")
		a.runCaptive(ctx, &n)
		return a.waitOnline(ctx, 15*time.Second, false)
	}
	l.Warn("connected but no internet and no captive script configured")
	return "", false
}

// records the new active network after a successful nmcli connect
func (a *App) refreshActive(ctx context.Context, n Network) {
	if cur, typ, err := a.activeNetwork(ctx); err == nil && cur != "" {
		a.network, a.netType = cur, typ
	} else {
		a.network, a.netType = n.SSID, "wifi"
	}
	a.ssid = n.SSID
}

func (a *App) switchTo(ctx context.Context, n Network) (string, bool) {
	l := lg("switch").With("ssid", n.SSID)
	if ctx.Err() != nil {
		return "", false
	}
	l.Info("switching network", "from", label(a.network), "to", n.SSID)
	a.markChange()
	if err := a.connect(ctx, n); err != nil {
		l.Warn("switch failed", "err", err)
		return "", false
	}
	a.refreshActive(ctx, n)
	l.Info("now on network", "network", a.network)
	return a.bringOnline(ctx, n)
}

// looks for an approved network with higher priority than the current one and
// switches to it. If the switch fails, goes back to the previous network.
// Returns the public IP and whether we are online afterwards.
func (a *App) tryUpgrade(ctx context.Context, scan []ap, curIP string) (string, bool) {
	l := lg("upgrade")
	if !a.cfg.upgradeOn() || len(scan) == 0 {
		return curIP, true
	}
	if a.netType == "ethernet" {
		l.Debug("on ethernet, not upgrading to wifi")
		return curIP, true
	}

	curIdx := a.priority(a.ssid)
	if curIdx < 0 {
		curIdx = a.priority(a.network)
	}
	visible := map[string]ap{}
	for _, s := range scan {
		visible[s.SSID] = s
	}

	var target *Network
	var targetAP ap
	for i := range a.cfg.Networks {
		n := &a.cfg.Networks[i]
		if curIdx >= 0 && i >= curIdx {
			break // everything from here down is the same or worse than current
		}
		if n.SSID == a.ssid || n.SSID == a.network {
			continue
		}
		s, ok := visible[n.SSID]
		if !ok {
			l.Debug("better network not in range", "ssid", n.SSID, "priority", "#"+strconv.Itoa(i+1))
			continue
		}
		if s.Signal < a.cfg.UpgradeMinSig {
			l.Debug("better network too weak, skipping", "ssid", n.SSID,
				"signal", s.Signal, "min", a.cfg.UpgradeMinSig)
			continue
		}
		if until, bad := a.upgradeFail[n.SSID]; bad && time.Now().Before(until) {
			l.Debug("better network failed recently, cooling down", "ssid", n.SSID,
				"retry_in", rd(time.Until(until)))
			continue
		}
		target, targetAP = n, s
		break
	}

	curPrio := "unapproved"
	if curIdx >= 0 {
		curPrio = "#" + strconv.Itoa(curIdx+1)
	}
	if target == nil {
		l.Debug("no better network available", "current", label(a.ssid), "current_priority", curPrio)
		return curIP, true
	}

	prev, prevSSID := a.network, a.ssid
	l.Info("better network available, upgrading",
		"from", label(prev), "from_priority", curPrio,
		"to", target.SSID, "to_priority", "#"+strconv.Itoa(a.priority(target.SSID)+1),
		"signal", fmt.Sprintf("%d%%", targetAP.Signal))

	ip, ok := a.switchTo(ctx, *target)
	if ok {
		a.upgrades++
		l.Info("upgrade successful", "from", label(prev), "to", target.SSID, "ip", ip)
		return ip, true
	}
	if ctx.Err() != nil {
		return "", false
	}

	a.upgradeFail[target.SSID] = time.Now().Add(a.cfg.UpgradeCooldown.Duration)
	l.Warn("upgrade failed, going back to previous network",
		"failed", target.SSID, "previous", label(prev), "cooldown", a.cfg.UpgradeCooldown.Duration)
	if prev == "" {
		return "", false
	}
	back := Network{SSID: prev}
	if c := a.lookup(prevSSID, prev); c != nil {
		back = *c
		back.SSID = prev // profile name, so nmcli reuses the saved profile
	}
	if err := a.connect(ctx, back); err != nil {
		l.Error("could not go back to previous network", "previous", prev, "err", err)
		return "", false
	}
	a.refreshActive(ctx, back)
	if prevSSID != "" {
		a.ssid = prevSSID
	}
	l.Info("back on previous network", "network", a.network)
	return a.bringOnline(ctx, back)
}

// called when the internet check fails
func (a *App) recover(ctx context.Context) (string, bool) {
	l := lg("recover")
	l.Info("starting recovery", "network", label(a.network))

	// 1. current network may just need a captive portal login
	if n := a.lookup(a.ssid, a.network); n != nil && n.CaptiveScript != "" {
		if since := time.Since(a.lastCaptive); since > 60*time.Second {
			l.Info("current network has a captive script, trying it first", "ssid", n.SSID)
			a.runCaptive(ctx, n)
			if ip, ok := a.waitOnline(ctx, 15*time.Second, false); ok {
				return ip, true
			}
		} else {
			l.Debug("captive script ran recently, skipping", "since", rd(since))
		}
	}
	if ctx.Err() != nil {
		return "", false
	}

	// 2. forced scan, then connect to the first approved network that is in range
	scan, err := a.scanWifi(ctx, "yes")
	if err != nil {
		if ctx.Err() != nil {
			return "", false
		}
		l.Warn("forced wifi rescan failed, using cached scan results", "err", err)
		scan, err = a.scanWifi(ctx, "no")
	}
	if err != nil {
		l.Error("wifi scan failed", "err", err)
		return "", false
	}
	a.logScan(scan, a.ssid)
	avail := map[string]bool{}
	for _, s := range scan {
		avail[s.SSID] = true
	}

	var candidates, missing []string
	for _, n := range a.cfg.Networks {
		switch {
		case n.SSID == a.network || n.SSID == a.ssid:
			l.Debug("skipping current network", "ssid", n.SSID)
		case avail[n.SSID]:
			candidates = append(candidates, n.SSID)
		default:
			missing = append(missing, n.SSID)
		}
	}
	l.Info("recovery candidates", "in_range", strings.Join(candidates, ","), "not_in_range", strings.Join(missing, ","))
	if len(candidates) == 0 {
		l.Warn("no approved networks available to connect to")
		return "", false
	}
	for _, n := range a.cfg.Networks {
		if ctx.Err() != nil {
			return "", false
		}
		if !avail[n.SSID] || n.SSID == a.network || n.SSID == a.ssid {
			continue
		}
		if ip, ok := a.switchTo(ctx, n); ok {
			return ip, true
		}
		if ctx.Err() == nil {
			a.upgradeFail[n.SSID] = time.Now().Add(a.cfg.UpgradeCooldown.Duration)
			l.Warn("candidate failed, trying next", "ssid", n.SSID)
		}
	}
	l.Warn("all candidate networks failed")
	return "", false
}
