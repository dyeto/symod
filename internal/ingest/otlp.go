// Package ingest receives OTLP/HTTP trace exports and turns them into model spans.
package ingest

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Encoding is the wire format of an OTLP request.
type Encoding int

const (
	EncodingProto Encoding = iota
	EncodingJSON
)

// EncodingFor picks the encoding from a Content-Type header.
func EncodingFor(contentType string) (Encoding, error) {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil && contentType != "" {
		return 0, fmt.Errorf("bad content type %q", contentType)
	}
	switch mt {
	case "application/x-protobuf", "application/protobuf", "":
		return EncodingProto, nil
	case "application/json":
		return EncodingJSON, nil
	}
	return 0, fmt.Errorf("unsupported content type %q", contentType)
}

// Decode parses an OTLP trace export request.
func Decode(body []byte, enc Encoding) (*coltrace.ExportTraceServiceRequest, error) {
	req := &coltrace.ExportTraceServiceRequest{}
	if enc == EncodingProto {
		if err := proto.Unmarshal(body, req); err != nil {
			return nil, fmt.Errorf("decode protobuf: %w", err)
		}
		return req, nil
	}
	fixed, err := hexIDsToBase64(body)
	if err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(fixed, req); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}
	return req, nil
}

// EncodeResponse returns an empty export response in the request's encoding.
func EncodeResponse(enc Encoding) ([]byte, string) {
	resp := &coltrace.ExportTraceServiceResponse{}
	if enc == EncodingJSON {
		b, _ := protojson.Marshal(resp)
		return b, "application/json"
	}
	b, _ := proto.Marshal(resp)
	return b, "application/x-protobuf"
}

// OTLP/JSON encodes trace and span IDs as hex, while protojson expects base64
// for bytes fields. Rewrite them before unmarshalling.
var idFields = map[string]bool{"traceId": true, "spanId": true, "parentSpanId": true}

func hexIDsToBase64(body []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	fixIDs(v)
	return json.Marshal(v)
}

func fixIDs(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if s, ok := child.(string); ok && idFields[k] {
				if b, err := hex.DecodeString(s); err == nil && s != "" {
					t[k] = base64.StdEncoding.EncodeToString(b)
				}
				continue
			}
			fixIDs(child)
		}
	case []any:
		for _, child := range t {
			fixIDs(child)
		}
	}
}
