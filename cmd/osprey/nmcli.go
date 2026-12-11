package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// one visible wifi network (best signal if several access points share the SSID)
type ap struct {
	SSID     string
	Signal   int
	Security string
	InUse    bool
}

func (a *App) nmcli(ctx context.Context, args ...string) (string, error) {
	return run(ctx, "nmcli", args...)
}

// name and type of the active wifi/ethernet connection ("" if none)
func (a *App) activeNetwork(ctx context.Context) (name, typ string, err error) {
	out, err := a.nmcli(ctx, "-t", "-f", "TYPE,STATE,CONNECTION", "device", "status")
	if err != nil {
		return "", "", err
	}
	for _, l := range lines(out) {
		f := splitTerse(l)
		if len(f) < 3 {
			continue
		}
		if (f[0] == "wifi" || f[0] == "ethernet") && strings.HasPrefix(f[1], "connected") {
			lg("nmcli").Debug("active connection found", "type", f[0], "connection", f[2])
			return f[2], f[0], nil
		}
	}
	lg("nmcli").Debug("no active wifi/ethernet connection")
	return "", "", nil
}

// rescan: "yes", "no" or "auto"
func (a *App) scanWifi(ctx context.Context, rescan string) ([]ap, error) {
	args := []string{"-t", "-f", "IN-USE,SSID,SIGNAL,SECURITY", "device", "wifi", "list"}
	if a.cfg.Interface != "" {
		args = append(args, "ifname", a.cfg.Interface)
	}
	args = append(args, "--rescan", rescan)
	out, err := a.nmcli(ctx, args...)
	if err != nil {
		return nil, err
	}
	best := map[string]*ap{}
	for _, l := range lines(out) {
		f := splitTerse(l)
		if len(f) < 4 || f[1] == "" {
			continue
		}
		sig, _ := strconv.Atoi(f[2])
		sec := f[3]
		if sec == "" || sec == "--" {
			sec = "open"
		}
		inUse := strings.TrimSpace(f[0]) == "*"
		cur, ok := best[f[1]]
		if !ok {
			best[f[1]] = &ap{SSID: f[1], Signal: sig, Security: sec, InUse: inUse}
			continue
		}
		if sig > cur.Signal {
			cur.Signal = sig
			cur.Security = sec
		}
		cur.InUse = cur.InUse || inUse
	}
	res := make([]ap, 0, len(best))
	for _, v := range best {
		res = append(res, *v)
	}
	lg("nmcli").Debug("wifi scan complete", "rescan", rescan, "visible_count", len(res))
	return res, nil
}

// logs the scan summary plus only the approved networks that are in range,
// in priority order (unapproved networks are counted but never listed)
func (a *App) logScan(scan []ap, cur string) {
	l := lg("scan")
	var approved []ap
	for _, s := range scan {
		if a.priority(s.SSID) >= 0 {
			approved = append(approved, s)
		}
	}
	sort.Slice(approved, func(i, j int) bool {
		return a.priority(approved[i].SSID) < a.priority(approved[j].SSID)
	})
	l.Info("wifi scan", "visible", len(scan), "approved_in_range", len(approved),
		"approved_total", len(a.cfg.Networks), "current", label(cur))
	for _, s := range approved {
		l.Debug("approved network in range", "ssid", s.SSID, "signal", fmt.Sprintf("%d%%", s.Signal),
			"security", s.Security, "priority", "#"+strconv.Itoa(a.priority(s.SSID)+1),
			"current", s.SSID == cur)
	}
}

func (a *App) profileExists(ctx context.Context, name string) bool {
	out, err := a.nmcli(ctx, "-t", "-f", "NAME", "connection", "show")
	if err != nil {
		lg("nmcli").Warn("could not list saved profiles", "err", err)
		return false
	}
	for _, l := range lines(out) {
		if f := splitTerse(l); len(f) > 0 && f[0] == name {
			return true
		}
	}
	return false
}

func (a *App) connect(ctx context.Context, n Network) error {
	l := lg("nmcli").With("ssid", n.SSID)
	secs := fmt.Sprint(int(a.cfg.ConnectTimeout.Seconds()))
	cctx, cancel := context.WithTimeout(ctx, a.cfg.ConnectTimeout.Duration+5*time.Second)
	defer cancel()

	var args []string
	method := ""
	if a.profileExists(cctx, n.SSID) {
		method = "saved-profile"
		args = []string{"-w", secs, "connection", "up", "id", n.SSID}
	} else {
		method = "new-connection"
		args = []string{"-w", secs, "device", "wifi", "connect", n.SSID}
		if n.Password != "" {
			args = append(args, "password", n.Password)
		}
	}
	if a.cfg.Interface != "" {
		args = append(args, "ifname", a.cfg.Interface)
	}

	l.Info("connect attempt started", "method", method, "timeout", a.cfg.ConnectTimeout.Duration)
	start := time.Now()
	out, err := a.nmcli(cctx, args...)
	if err != nil {
		l.Error("connect attempt failed", "method", method, "dur", rd(time.Since(start)), "err", err)
		return err
	}
	l.Info("connect attempt succeeded", "method", method, "dur", rd(time.Since(start)),
		"nmcli_output", strings.TrimSpace(out))
	return nil
}
