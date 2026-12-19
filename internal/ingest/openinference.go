package ingest

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/dyeto/symod/internal/model"
)

// OpenInference semantic conventions:
// https://github.com/Arize-ai/openinference/blob/main/spec/semantic_conventions.md

var oiKinds = map[string]string{
	"LLM":       model.KindLLM,
	"TOOL":      model.KindTool,
	"CHAIN":     model.KindChain,
	"AGENT":     model.KindAgent,
	"RETRIEVER": model.KindRetriever,
	"EMBEDDING": model.KindEmbedding,
	"RERANKER":  model.KindReranker,
	"GUARDRAIL": model.KindGuardrail,
	"EVALUATOR": model.KindEvaluator,
}

// applyOpenInference fills sp from OpenInference attributes and removes from
// attrs the keys whose content is now held elsewhere (inputs, outputs,
// messages, documents), so payloads are not stored twice.
func applyOpenInference(sp *model.Span, attrs map[string]any) {
	if k, ok := attrs["openinference.span.kind"].(string); ok {
		if kind, ok := oiKinds[strings.ToUpper(k)]; ok {
			sp.Kind = kind
		}
	}
	p := &sp.Payload
	p.Input = takeString(attrs, "input.value")
	p.InputMime = takeString(attrs, "input.mime_type")
	p.Output = takeString(attrs, "output.value")
	p.OutputMime = takeString(attrs, "output.mime_type")

	sp.Model = spanModel(attrs)
	sp.TokensIn = toInt(attrs["llm.token_count.prompt"])
	sp.TokensOut = toInt(attrs["llm.token_count.completion"])
	sp.CacheRead = toInt(attrs["llm.token_count.prompt_details.cache_read"])
	sp.CacheWrite = toInt(attrs["llm.token_count.prompt_details.cache_write"])
	if v, ok := attrs["llm.cost.total"]; ok {
		c := toFloat(v)
		sp.Cost = &c
	}
	sp.SessionID = str(attrs["session.id"])

	p.MessagesIn = takeMessages(attrs, "llm.input_messages.")
	p.MessagesOut = takeMessages(attrs, "llm.output_messages.")
	p.Documents = takeDocuments(attrs, "retrieval.documents.")
	dropVectors(sp, attrs)

	if name := str(attrs["tool.name"]); name != "" || sp.Kind == model.KindTool {
		if name == "" {
			name = sp.Name
		}
		p.Tool = &model.Tool{
			Name:        name,
			Description: str(attrs["tool.description"]),
			Parameters:  str(attrs["tool.parameters"]),
		}
	}
}

func takeString(attrs map[string]any, key string) string {
	v := str(attrs[key])
	delete(attrs, key)
	return v
}

// indexed groups keys "<prefix><n>.<rest>" by n, removing them from attrs.
func indexed(attrs map[string]any, prefix string) (map[int]map[string]any, []int) {
	groups := map[int]map[string]any{}
	for k, v := range attrs {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := k[len(prefix):]
		dot := strings.IndexByte(rest, '.')
		if dot < 0 {
			continue
		}
		n, err := strconv.Atoi(rest[:dot])
		if err != nil {
			continue
		}
		if groups[n] == nil {
			groups[n] = map[string]any{}
		}
		groups[n][rest[dot+1:]] = v
		delete(attrs, k)
	}
	idx := make([]int, 0, len(groups))
	for n := range groups {
		idx = append(idx, n)
	}
	sort.Ints(idx)
	return groups, idx
}

func takeMessages(attrs map[string]any, prefix string) []model.Message {
	groups, idx := indexed(attrs, prefix)
	var msgs []model.Message
	for _, n := range idx {
		f := groups[n]
		m := model.Message{
			Role:       str(f["message.role"]),
			Content:    str(f["message.content"]),
			Name:       str(f["message.name"]),
			ToolCallID: str(f["message.tool_call_id"]),
		}
		if m.Content == "" {
			// Multimodal content: message.contents.<k>.message_content.text
			parts, pidx := indexed(f, "message.contents.")
			var texts []string
			for _, k := range pidx {
				if t := str(parts[k]["message_content.text"]); t != "" {
					texts = append(texts, t)
				}
			}
			m.Content = strings.Join(texts, "\n")
		}
		calls, cidx := indexed(f, "message.tool_calls.")
		for _, k := range cidx {
			c := calls[k]
			m.ToolCalls = append(m.ToolCalls, model.ToolCall{
				ID:        str(c["tool_call.id"]),
				Name:      str(c["tool_call.function.name"]),
				Arguments: str(c["tool_call.function.arguments"]),
			})
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func takeDocuments(attrs map[string]any, prefix string) []model.Document {
	groups, idx := indexed(attrs, prefix)
	var docs []model.Document
	for _, n := range idx {
		f := groups[n]
		docs = append(docs, model.Document{
			ID:      str(f["document.id"]),
			Content: str(f["document.content"]),
			Score:   toFloat(f["document.score"]),
		})
	}
	return docs
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func toInt(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}

func toFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}
