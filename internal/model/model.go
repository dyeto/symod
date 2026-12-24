// Package model holds symod's internal, convention-independent span model.
package model

// Span kinds. OpenInference kinds map onto these; anything unknown is KindSpan.
const (
	KindLLM       = "llm"
	KindTool      = "tool"
	KindChain     = "chain"
	KindAgent     = "agent"
	KindRetriever = "retriever"
	KindEmbedding = "embedding"
	KindReranker  = "reranker"
	KindGuardrail = "guardrail"
	KindEvaluator = "evaluator"
	KindSpan      = "span"
)

// Span statuses.
const (
	StatusUnset = "unset"
	StatusOK    = "ok"
	StatusError = "error"
)

// Span is one normalized span, ready to store.
type Span struct {
	TraceID       string `json:"trace_id"`
	SpanID        string `json:"span_id"`
	ParentID      string `json:"parent_id,omitempty"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Service       string `json:"service"`
	Model         string `json:"model,omitempty"`
	StartNs       int64  `json:"start_ns"`
	EndNs         int64  `json:"end_ns"`
	Status        string `json:"status"`
	StatusMessage string `json:"status_message,omitempty"`
	TokensIn      int64  `json:"tokens_in"`
	TokensOut     int64  `json:"tokens_out"`
	// CacheRead and CacheWrite are the part of TokensIn read from or written to the prompt cache.
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
	// Cost is in USD: reported by the instrumentation, else computed from the
	// price table. Nil when unknown (no tokens, or a model without a price).
	Cost      *float64 `json:"cost,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	// ExperimentID, ExperimentName and Item come from symod.experiment.id,
	// symod.experiment.name and symod.experiment.item.id, set on the root span
	// of each item's trace. The name is not stored on the span: it names the
	// run (the experiments table).
	ExperimentID   string `json:"experiment_id,omitempty"`
	ExperimentName string `json:"-"`
	Item           string `json:"item,omitempty"`

	Payload Payload `json:"payload"`
}

// Payload is the heavy part of a span, stored separately.
type Payload struct {
	Input       string         `json:"input,omitempty"`
	InputMime   string         `json:"input_mime,omitempty"`
	Output      string         `json:"output,omitempty"`
	OutputMime  string         `json:"output_mime,omitempty"`
	MessagesIn  []Message      `json:"messages_in,omitempty"`
	MessagesOut []Message      `json:"messages_out,omitempty"`
	Tool        *Tool          `json:"tool,omitempty"`
	Documents   []Document     `json:"documents,omitempty"`
	Attributes  map[string]any `json:"attributes,omitempty"`
	Events      []Event        `json:"events,omitempty"`
	// Truncated lists the fields cut to the size limit, with their original size in bytes.
	Truncated map[string]int `json:"truncated,omitempty"`
}

// Message is one chat message sent to or returned by a model.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolCall is a model's request to call a tool.
type ToolCall struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Arguments string `json:"arguments,omitempty"`
}

// Tool describes the tool a TOOL span executed.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  string `json:"parameters,omitempty"`
}

// Document is one retrieved document.
type Document struct {
	ID      string  `json:"id,omitempty"`
	Content string  `json:"content,omitempty"`
	Score   float64 `json:"score,omitempty"`
}

// Event is a span event, e.g. an exception.
type Event struct {
	Name       string         `json:"name"`
	TimeNs     int64          `json:"time_ns"`
	Attributes map[string]any `json:"attributes,omitempty"`
}
