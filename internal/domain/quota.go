package domain

// Quota contract, confirmed 2026-12-13 from github.com/dh-kam/agent-profile
// source (internal/domain/usage/usage.go, internal/adapter/cli/usage.go):
//
//	agent-profile usage --format json   -> JSON array of UsageReport
//	(single profile+tool prints one object instead of an array)
//
// UsageReport: tool, profile, account?, plan?, status,
//   primary_window?, secondary_window?, tertiary_window?,
//   groups[]? {name, description?, primary/secondary/tertiary_window?, windows[]?},
//   credits? {has_credits, unlimited, balance?, used?, limit?},
//   reset_credits?, expires_at?, subscription_until?, details?, updated_at?
// WindowUsage: label, remaining_percent (authoritative; 0 = exhausted),
//   used_percent (= 100 - remaining), window? (ns), resets_after? (ns),
//   resets_at? (RFC3339)
// Status examples: "Active", "Active (cached)", "Rate limited",
//   "Not logged in", "Token expired", "Offline", "No usage provider".
//
// Normalization: one entry per account x pool (tool/profile/pool-label).
// percent = used percent, remaining_percent kept alongside. A report with
// no windows (e.g. not logged in) becomes one entry with percent=nil and
// state "unknown" — never exhausted. Exhausted only on explicit
// remaining_percent == 0. observed_at comes from updated_at when present.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

type apWindow struct {
	Label            string     `json:"label"`
	RemainingPercent *float64   `json:"remaining_percent"`
	UsedPercent      *float64   `json:"used_percent"`
	ResetsAt         *time.Time `json:"resets_at"`
}

type apGroup struct {
	Name            string      `json:"name"`
	PrimaryWindow   *apWindow   `json:"primary_window"`
	SecondaryWindow *apWindow   `json:"secondary_window"`
	TertiaryWindow  *apWindow   `json:"tertiary_window"`
	Windows         []*apWindow `json:"windows"`
}

type apReport struct {
	Tool            string          `json:"tool"`
	Profile         string          `json:"profile"`
	Account         string          `json:"account"`
	Plan            string          `json:"plan"`
	Status          string          `json:"status"`
	PrimaryWindow   *apWindow       `json:"primary_window"`
	SecondaryWindow *apWindow       `json:"secondary_window"`
	TertiaryWindow  *apWindow       `json:"tertiary_window"`
	Groups          []apGroup       `json:"groups"`
	Credits         json.RawMessage `json:"credits"`
	ResetCredits    *int            `json:"reset_credits"`
	UpdatedAt       *time.Time      `json:"updated_at"`
}

func clampPct(p float64) float64 { return math.Max(0, math.Min(100, p)) }

func round1(p float64) float64 { return math.Round(p*10) / 10 }

// ParseAgentProfileUsage turns agent-profile usage JSON into normalized
// quota entries for POST /api/quota.
func ParseAgentProfileUsage(raw []byte, now time.Time) ([]map[string]any, error) {
	var reports []apReport
	if err := json.Unmarshal(raw, &reports); err != nil {
		var single apReport
		if err2 := json.Unmarshal(raw, &single); err2 != nil {
			return nil, fmt.Errorf("usage json: %w", err)
		}
		reports = []apReport{single}
	}
	var entries []map[string]any
	for _, r := range reports {
		observed := now
		if r.UpdatedAt != nil {
			observed = *r.UpdatedAt
		}
		base := map[string]any{
			"tool": r.Tool, "profile": r.Profile, "account": r.Account,
			"status": r.Status, "observed_at": observed.UTC().Format(time.RFC3339),
		}
		detail := map[string]any{}
		if r.Plan != "" {
			detail["plan"] = r.Plan
		}
		if len(r.Credits) > 0 {
			var credits any
			if json.Unmarshal(r.Credits, &credits) == nil {
				detail["credits"] = credits
			}
		}
		if r.ResetCredits != nil {
			detail["reset_credits"] = *r.ResetCredits
		}
		addWindow := func(pool string, w *apWindow) {
			if w == nil {
				return
			}
			e := map[string]any{}
			for k, v := range base {
				e[k] = v
			}
			label := w.Label
			if label == "" {
				label = pool
			}
			e["pool"] = label
			d := map[string]any{}
			for k, v := range detail {
				d[k] = v
			}
			e["detail"] = d
			var remaining *float64
			if w.RemainingPercent != nil {
				v := round1(clampPct(*w.RemainingPercent))
				remaining = &v
			} else if w.UsedPercent != nil {
				v := round1(100 - clampPct(*w.UsedPercent))
				remaining = &v
			}
			if remaining == nil {
				e["percent"], e["remaining_percent"], e["state"] = nil, nil, "unknown"
			} else {
				e["remaining_percent"] = *remaining
				e["percent"] = round1(100 - *remaining)
				if *remaining == 0 {
					e["state"] = "exhausted"
				} else {
					e["state"] = "ok"
				}
			}
			if w.ResetsAt != nil {
				e["reset_at"] = w.ResetsAt.UTC().Format(time.RFC3339)
			} else {
				e["reset_at"] = nil
			}
			entries = append(entries, e)
		}
		before := len(entries)
		addWindow("primary", r.PrimaryWindow)
		addWindow("secondary", r.SecondaryWindow)
		addWindow("tertiary", r.TertiaryWindow)
		for _, g := range r.Groups {
			prefix := g.Name + "/"
			addWindow(prefix+"primary", g.PrimaryWindow)
			addWindow(prefix+"secondary", g.SecondaryWindow)
			addWindow(prefix+"tertiary", g.TertiaryWindow)
			for _, w := range g.Windows {
				addWindow(prefix, w)
			}
		}
		if len(entries) == before {
			// No windows: keep the account visible as unknown, never exhausted.
			e := map[string]any{}
			for k, v := range base {
				e[k] = v
			}
			e["pool"] = "default"
			e["percent"], e["remaining_percent"], e["reset_at"] = nil, nil, nil
			e["state"] = "unknown"
			e["detail"] = detail
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// QuotaState classifies a stored quota row for display. Stale is separate
// from unknown/exhausted: old data is labeled, not converted.
func QuotaState(percent any, state string, updated, now float64) (string, bool) {
	stale := now-updated > 900 // 15 min without a fresh snapshot
	if percent == nil {
		return "unknown", stale
	}
	if state == "exhausted" {
		return "exhausted", stale
	}
	if strings.EqualFold(state, "unknown") {
		return "unknown", stale
	}
	return "ok", stale
}
