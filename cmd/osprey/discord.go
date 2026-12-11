package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Embed colours (decimal values, as Discord expects).
const (
	colorGreen = 0x57F287
	colorBlue  = 0x5865F2
)

type embedField struct {
	Name   string
	Value  string
	Inline bool
}

// embed is a Discord rich embed.
type embed struct {
	Title       string
	Description string
	Color       int
	Fields      []embedField
}

// posts the embed to the configured Discord webhook
func (a *App) notify(ctx context.Context, e embed) {
	l := lg("discord")
	if a.cfg.Discord.WebhookURL == "" {
		l.Warn("no [discord] webhook_url configured, notification skipped", "title", e.Title)
		return
	}

	// Discord rejects empty field values
	fields := make([]map[string]any, 0, len(e.Fields))
	for _, f := range e.Fields {
		val := f.Value
		if val == "" {
			val = "-"
		}
		fields = append(fields, map[string]any{"name": f.Name, "value": val, "inline": f.Inline})
	}
	em := map[string]any{
		"title":     e.Title,
		"color":     e.Color,
		"fields":    fields,
		"footer":    map[string]any{"text": "osprey • " + a.hostname},
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}
	if e.Description != "" {
		em["description"] = e.Description
	}
	b, err := json.Marshal(map[string]any{"embeds": []map[string]any{em}})
	if err != nil {
		l.Error("failed to build notification payload", "err", err)
		return
	}

	l.Info("sending notification", "title", e.Title)
	start := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, a.cfg.Discord.WebhookURL, bytes.NewReader(b))
	if err != nil {
		l.Error("notification failed", "err", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		l.Error("notification failed", "dur", rd(time.Since(start)), "err", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		l.Error("notification rejected", "status", resp.StatusCode,
			"body", strings.TrimSpace(string(body)), "dur", rd(time.Since(start)))
		return
	}
	l.Info("notification sent", "status", resp.StatusCode, "dur", rd(time.Since(start)))
}
