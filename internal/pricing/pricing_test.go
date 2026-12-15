package pricing

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"claude-sonnet-4-5-20250929":                   "claude-sonnet-4-5",
		"anthropic/claude-opus-4-5":                    "claude-opus-4-5",
		"us.anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-4-5",
		"claude-opus-4-5@20251101":                     "claude-opus-4-5",
		"gpt-4o-2024-08-06":                            "gpt-4o",
		"models/gemini-2.5-pro":                        "gemini-2.5-pro",
		"claude-3-5-sonnet-latest":                     "claude-3-5-sonnet",
		" GPT-4o-mini ":                                "gpt-4o-mini",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCost(t *testing.T) {
	c, ok := Cost("claude-sonnet-4-5", Usage{Input: 1_000_000, Output: 100_000})
	if !ok || math.Abs(c-4.5) > 1e-9 {
		t.Fatalf("got %v %v, want 4.5", c, ok)
	}
	// 1M input of which 800k cache reads at $0.30 and 100k cache writes at $3.75.
	c, _ = Cost("claude-sonnet-4-5", Usage{Input: 1_000_000, CacheRead: 800_000, CacheWrite: 100_000})
	want := 0.1*3 + 0.8*0.3 + 0.1*3.75
	if math.Abs(c-want) > 1e-9 {
		t.Fatalf("cache cost %v, want %v", c, want)
	}
	if _, ok := Cost("o3-pro", Usage{Input: 10}); ok {
		t.Fatal("o3-pro must not be priced as o3")
	}
	if _, ok := Cost("", Usage{Input: 10}); ok {
		t.Fatal("empty model priced")
	}
	if c, ok := Cost("meta/muse-ember-1.1:free", Usage{Input: 1000, Output: 500}); !ok || c != 0 {
		t.Fatalf(":free model: %v %v, want 0 true", c, ok)
	}
	if c, ok := Cost("mistral-small-latest", Usage{Input: 1_000_000, Output: 1_000_000}); !ok || math.Abs(c-0.75) > 1e-9 {
		t.Fatalf("mistral-small-latest: %v %v, want 0.75", c, ok)
	}
}

func TestLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	os.WriteFile(path, []byte(`{"models":{"my-local-llm":{"input":1,"output":2},"gpt-4o":{"input":9,"output":9}}}`), 0o644)
	if n, err := LoadFile(path); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if c, ok := Cost("My-Local-LLM", Usage{Input: 1_000_000, Output: 1_000_000}); !ok || c != 3 {
		t.Fatalf("custom model: %v %v", c, ok)
	}
	if p, _ := Lookup("gpt-4o"); p.Input != 9 {
		t.Fatalf("override not applied: %+v", p)
	}
	if _, ok := Lookup("claude-opus-5-5"); !ok {
		t.Fatal("built-in entries lost after merge")
	}
}
