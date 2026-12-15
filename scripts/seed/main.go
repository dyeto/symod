// Command seed sends the OTLP fixtures in testdata/otlp to a running symod,
// with fresh trace IDs and timestamps moved to now, plus one generated trace
// with a payload over the 1 MB limit. Dev tool only: not part of the binary.
//
//	go run ./scripts/seed [-url http://localhost:8338] [-n 1] [-spread 7d]
//
// With -spread, traces get random start times over that past window, and
// varied models and token counts, so the dashboard has history to show.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func main() {
	url := flag.String("url", "http://localhost:8338", "symod base URL")
	n := flag.Int("n", 1, "how many times to send each fixture")
	dir := flag.String("dir", "testdata/otlp", "fixture directory")
	spread := flag.String("spread", "", "spread traces over this past window with varied usage, e.g. 24h, 7d")
	flag.Parse()
	var spreadDur time.Duration
	if *spread != "" {
		d, err := parseSpread(*spread)
		if err != nil {
			fail("bad -spread: %v", err)
		}
		spreadDur = d
	}

	files, _ := filepath.Glob(filepath.Join(*dir, "*.json"))
	sort.Strings(files)
	if len(files) == 0 {
		fail("no fixtures in %s", *dir)
	}
	sent := 0
	for i := 0; i < *n; i++ {
		for j, f := range files {
			raw, err := os.ReadFile(f)
			if err != nil {
				fail("%v", err)
			}
			// Spread traces over the last minutes so the list looks realistic.
			ago := time.Duration((i*len(files)+j)*47) * time.Second
			if spreadDur > 0 {
				ago = time.Duration(mrand.Int64N(int64(spreadDur)))
				raw = vary(raw)
			}
			if *n > 1 {
				// Three rounds of fixtures per session, so sessions have a few turns.
				raw = suffixSession(raw, fmt.Sprintf("-%d", i/3+1))
			}
			post(*url, refresh(raw, time.Now().Add(-ago)), filepath.Base(f))
			sent++
		}
	}
	post(*url, largeTrace(), "generated large payload")
	fmt.Printf("sent %d traces to %s\n", sent+1, *url)
}

func parseSpread(s string) (time.Duration, error) {
	if d, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(d)
		return time.Duration(n) * 24 * time.Hour, err
	}
	return time.ParseDuration(s)
}

var seedModels = []string{"claude-sonnet-4-5", "claude-sonnet-4-5", "claude-haiku-4-5", "claude-opus-4-5", "gpt-4o-mini", "my-local-llm"}

// vary picks a random model for the trace and scales its token counts, so
// seeded history is not one flat line. "my-local-llm" has no price on purpose.
func vary(raw []byte) []byte {
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		fail("%v", err)
	}
	m := seedModels[mrand.IntN(len(seedModels))]
	scale := 0.3 + mrand.Float64()*3
	walk(doc, func(k string, v any, parent map[string]any) {
		if k != "value" {
			return
		}
		val, ok := v.(map[string]any)
		if !ok {
			return
		}
		switch key, _ := parent["key"].(string); {
		case key == "llm.model_name":
			val["stringValue"] = m
		case strings.HasPrefix(key, "llm.token_count."):
			n, _ := strconv.ParseFloat(fmt.Sprint(val["intValue"]), 64)
			val["intValue"] = strconv.Itoa(int(n * scale))
		}
	})
	b, _ := json.Marshal(doc)
	return b
}

// suffixSession appends suffix to every session.id in the request.
func suffixSession(raw []byte, suffix string) []byte {
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		fail("%v", err)
	}
	walk(doc, func(k string, v any, parent map[string]any) {
		if val, ok := v.(map[string]any); ok && k == "value" && parent["key"] == "session.id" {
			val["stringValue"] = fmt.Sprint(val["stringValue"]) + suffix
		}
	})
	b, _ := json.Marshal(doc)
	return b
}

// refresh gives every trace a new ID and moves all timestamps so the earliest
// span starts at start.
func refresh(raw []byte, start time.Time) []byte {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		fail("%v", err)
	}
	var minNs int64 = -1
	walk(doc, func(k string, v any, _ map[string]any) {
		if ns, ok := nanos(k, v); ok && (minNs < 0 || ns < minNs) {
			minNs = ns
		}
	})
	shift := start.UnixNano() - minNs
	ids := map[string]string{}
	walk(doc, func(k string, v any, parent map[string]any) {
		if ns, ok := nanos(k, v); ok {
			parent[k] = strconv.FormatInt(ns+shift, 10)
		}
		if s, ok := v.(string); ok && k == "traceId" {
			if ids[s] == "" {
				ids[s] = randomHex(16)
			}
			parent[k] = ids[s]
		}
	})
	b, _ := json.Marshal(doc)
	return b
}

func nanos(k string, v any) (int64, bool) {
	if !strings.HasSuffix(k, "UnixNano") {
		return 0, false
	}
	ns, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return ns, err == nil
}

func walk(v any, fn func(k string, v any, parent map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			fn(k, child, t)
			walk(child, fn)
		}
	case []any:
		for _, child := range t {
			walk(child, fn)
		}
	}
}

func largeTrace() []byte {
	now := time.Now()
	attr := func(k, v string) map[string]any {
		return map[string]any{"key": k, "value": map[string]any{"stringValue": v}}
	}
	big := strings.Repeat("This is a very long retrieved context paragraph. ", 32_000) // ~1.6 MB
	doc := map[string]any{"resourceSpans": []any{map[string]any{
		"resource": map[string]any{"attributes": []any{attr("service.name", "rag-app")}},
		"scopeSpans": []any{map[string]any{"spans": []any{map[string]any{
			"traceId":           randomHex(16),
			"spanId":            randomHex(8),
			"name":              "summarize_document",
			"startTimeUnixNano": strconv.FormatInt(now.Add(-3*time.Second).UnixNano(), 10),
			"endTimeUnixNano":   strconv.FormatInt(now.UnixNano(), 10),
			"status":            map[string]any{"code": 1},
			"attributes": []any{
				attr("openinference.span.kind", "LLM"),
				attr("llm.model_name", "gpt-4.1-mini"),
				attr("input.value", big),
				attr("output.value", "A short summary of a very long document."),
			},
		}}}},
	}}}
	b, _ := json.Marshal(doc)
	return b
}

func post(url string, body []byte, name string) {
	resp, err := http.Post(strings.TrimRight(url, "/")+"/v1/traces", "application/json", bytes.NewReader(body))
	if err != nil {
		fail("is symod running? %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail("%s: HTTP %d", name, resp.StatusCode)
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "seed: "+format+"\n", args...)
	os.Exit(1)
}
