package main

import (
	"fmt"
	"net/url"
	"strings"
)

// bx llm usage — what was used through the LLM connector, per day or month
// (llm.go has the rest of bx llm; split out to keep that file under its size
// budget).

type llmUsageRow struct {
	Day             string  `json:"day"`
	Month           string  `json:"month"`
	User            string  `json:"user"`
	Component       string  `json:"component"`
	Model           string  `json:"model"`
	Requests        int64   `json:"requests"`
	Failed          int64   `json:"failed"`
	InputTokens     int64   `json:"inputTokens"`
	OutputTokens    int64   `json:"outputTokens"`
	CachedTokens    int64   `json:"cachedTokens"`
	ReasoningTokens int64   `json:"reasoningTokens"`
	Cost            float64 `json:"cost"`
	Unpriced        int64   `json:"unpriced"`
}

func llmUsageCmd(args []string, jsonOut bool) error {
	pos, vals, on, err := llmFlags(args, map[string]bool{"--from": true, "--to": true, "--user": true, "--component": true, "--model": true}, map[string]bool{"--month": true})
	if err != nil || len(pos) != 0 {
		return fmt.Errorf("usage:\n%s", llmUsage)
	}
	q := url.Values{}
	if on["--month"] {
		q.Set("period", "month")
	}
	for flag, key := range map[string]string{"--from": "from", "--to": "to", "--user": "user", "--component": "component", "--model": "model"} {
		if v := vals[flag]; len(v) > 0 {
			q.Set(key, v[len(v)-1])
		}
	}
	var out struct {
		Period string        `json:"period"`
		From   string        `json:"from"`
		To     string        `json:"to"`
		Scope  string        `json:"scope"`
		Rows   []llmUsageRow `json:"rows"`
		Totals llmUsageRow   `json:"totals"`
	}
	var raw []byte
	path := "/api/xbin/llm/usage"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if err := llmCall("GET", path, nil, &out, &raw); err != nil {
		return err
	}
	if jsonOut {
		fmt.Println(strings.TrimSpace(string(raw)))
		return nil
	}
	whose := "everyone's"
	if out.Scope == "own" {
		whose = "your"
	}
	fmt.Printf("%s LLM usage, %s to %s (UTC), per %s\n", whose, out.From, out.To, out.Period)
	if len(out.Rows) == 0 {
		fmt.Println("  nothing used")
		return nil
	}
	fmt.Printf("  %-10s  %-14s  %-18s  %-26s  %6s  %10s  %10s  %9s\n", out.Period, "user", "component", "model", "calls", "in", "out", "cost")
	line := func(when string, r llmUsageRow) {
		cost := fmt.Sprintf("$%.4f", r.Cost)
		if r.Unpriced > 0 {
			cost += "+" // some calls on a model without a price
		}
		fmt.Printf("  %-10s  %-14s  %-18s  %-26s  %6d  %10d  %10d  %9s\n", when, orDash(r.User), orDash(r.Component), r.Model, r.Requests, r.InputTokens, r.OutputTokens, cost)
	}
	for _, r := range out.Rows {
		when := r.Day
		if when == "" {
			when = r.Month
		}
		line(when, r)
	}
	line("total", llmUsageRow{Model: "", Requests: out.Totals.Requests, InputTokens: out.Totals.InputTokens, OutputTokens: out.Totals.OutputTokens, Cost: out.Totals.Cost, Unpriced: out.Totals.Unpriced})
	if out.Totals.Unpriced > 0 {
		fmt.Println("  +: some calls used a model without a price (bx llm upstream set <name> --price …)")
	}
	return nil
}
