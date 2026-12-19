package ingest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dyeto/symod/internal/model"
	"github.com/dyeto/symod/internal/pricing"
)

// spanModel is the model of a span: llm.model_name, or embedding.model_name
// for an embedding call. OpenRouter's free variants are kept as such: the
// provider may report "vendor/name" for a request to "vendor/name:free", and
// only the ":free" suffix tells that the call cost nothing.
func spanModel(attrs map[string]any) string {
	m := str(attrs["llm.model_name"])
	params := attrs["llm.invocation_parameters"]
	if m == "" {
		m = str(attrs["embedding.model_name"])
		params = attrs["embedding.invocation_parameters"]
	}
	if m == "" || strings.HasSuffix(m, ":free") {
		return m
	}
	var p struct {
		Model string `json:"model"`
	}
	if s, ok := params.(string); ok && json.Unmarshal([]byte(s), &p) == nil {
		if base, ok := strings.CutSuffix(p.Model, ":free"); ok && pricing.Normalize(base) == pricing.Normalize(m) {
			return m + ":free"
		}
	}
	return m
}

// minVector is the shortest list of numbers taken for an embedding vector.
const minVector = 8

// dropVectors removes the vectors of an embedding span: they are large
// (40 KB for one text), sent twice (in the attributes and in the raw
// response) and unreadable. The texts, the model and the usage stay; each
// vector becomes "[N floats]".
func dropVectors(sp *model.Span, attrs map[string]any) {
	if sp.Kind != model.KindEmbedding {
		return
	}
	for k := range attrs {
		if strings.HasPrefix(k, "embedding.embeddings.") && strings.HasSuffix(k, ".embedding.vector") {
			delete(attrs, k)
		}
	}
	sp.Payload.Output = shortenVectors(sp.Payload.Output)
}

// shortenVectors replaces, in a JSON document, the lists of numbers and the
// base64 "embedding" strings by their size. Anything else is returned as is.
func shortenVectors(s string) string {
	if s == "" || (s[0] != '{' && s[0] != '[') {
		return s
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber() // keeps the other numbers as written
	var v any
	if d.Decode(&v) != nil {
		return s
	}
	changed := false
	var walk func(v any, key string) any
	walk = func(v any, key string) any {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				t[k] = walk(x, k)
			}
		case []any:
			if isVector(t) {
				changed = true
				return fmt.Sprintf("[%d floats]", len(t))
			}
			for i, x := range t {
				t[i] = walk(x, "")
			}
		case string:
			if key == "embedding" && len(t) > 64 {
				changed = true
				return fmt.Sprintf("[base64, %d chars]", len(t))
			}
		}
		return v
	}
	v = walk(v, "")
	if !changed {
		return s
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return s
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func isVector(a []any) bool {
	if len(a) < minVector {
		return false
	}
	for _, x := range a {
		if _, ok := x.(json.Number); !ok {
			return false
		}
	}
	return true
}
