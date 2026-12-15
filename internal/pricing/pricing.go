// Package pricing turns token counts into USD cost from a per-model price table.
package pricing

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
)

//go:embed prices.json
var defaultPrices []byte

// Price is USD per 1M tokens. CacheRead and CacheWrite fall back to Input when nil.
type Price struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`
}

// Usage is the token counts of one model call. Input includes the cached
// tokens (CacheRead and CacheWrite are a breakdown of it, as in OpenInference).
type Usage struct {
	Input, Output, CacheRead, CacheWrite int64
}

var (
	mu     sync.RWMutex
	prices = mustParse(defaultPrices)
)

type file struct {
	Models map[string]Price `json:"models"`
}

func mustParse(b []byte) map[string]Price {
	m, err := parse(b)
	if err != nil {
		panic(err)
	}
	return m
}

func parse(b []byte) (map[string]Price, error) {
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	out := make(map[string]Price, len(f.Models))
	for k, v := range f.Models {
		out[strings.ToLower(k)] = v
	}
	return out, nil
}

// LoadFile merges the prices in path (same format as prices.json) over the
// built-in table. Entries in the file win.
func LoadFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	extra, err := parse(b)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", path, err)
	}
	mu.Lock()
	defer mu.Unlock()
	merged := make(map[string]Price, len(prices)+len(extra))
	for k, v := range prices {
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	prices = merged
	return len(extra), nil
}

var (
	dateSuffix   = regexp.MustCompile(`(-\d{8}|-\d{4}-\d{2}-\d{2}|-latest)$`)
	bedrockVer   = regexp.MustCompile(`-v\d+(:\d+)?$`)
	vertexAtDate = regexp.MustCompile(`@.*$`)
)

// Normalize maps a model name as instrumentations report it onto a price-table
// key: lowercase, no provider prefix ("anthropic/", "models/", Bedrock's
// "us.anthropic."), no version or date suffix.
func Normalize(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if i := strings.Index(m, "anthropic."); i >= 0 {
		m = m[i+len("anthropic."):]
	}
	m = vertexAtDate.ReplaceAllString(m, "")
	m = bedrockVer.ReplaceAllString(m, "")
	m = dateSuffix.ReplaceAllString(m, "")
	return m
}

// Lookup returns the price of model by exact match on its normalized name.
// There is no fuzzy matching: "o3-pro" priced as "o3" would be 10x off, so an
// unknown model stays unpriced until it is added with SYMOD_PRICES. The one
// rule: a model ending in ":free" (OpenRouter's free variants) costs 0, unless
// the table lists it.
func Lookup(model string) (Price, bool) {
	m := Normalize(model)
	mu.RLock()
	p, ok := prices[m]
	mu.RUnlock()
	if !ok && strings.HasSuffix(m, ":free") {
		return Price{}, true
	}
	return p, ok
}

// Cost returns the USD cost of u on model, and false if the model has no price.
func Cost(model string, u Usage) (float64, bool) {
	p, ok := Lookup(model)
	if !ok {
		return 0, false
	}
	cr, cw := p.Input, p.Input
	if p.CacheRead != nil {
		cr = *p.CacheRead
	}
	if p.CacheWrite != nil {
		cw = *p.CacheWrite
	}
	plain := u.Input - u.CacheRead - u.CacheWrite
	if plain < 0 {
		plain = 0
	}
	return (float64(plain)*p.Input + float64(u.CacheRead)*cr + float64(u.CacheWrite)*cw +
		float64(u.Output)*p.Output) / 1e6, true
}
