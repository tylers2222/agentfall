package ingest

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/tylers2222/agentfall/internal/domain"
)

const maxBodyBytes = 16 << 20 // 16 MiB, after decompression

// Handler serves the OTLP/HTTP trace endpoint, POST /v1/traces.
func Handler(p *Pipeline, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/traces", func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var decode func([]byte) ([]domain.Span, error)
		switch mediaType {
		case "application/x-protobuf":
			decode = decodeProtobuf
		case "application/json":
			decode = decodeJSON
		default:
			http.Error(w, "content type must be application/x-protobuf or application/json", http.StatusUnsupportedMediaType)
			return
		}

		body, err := readBody(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		spans, err := decode(body)
		if err != nil { // the request itself is unreadable
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// One bad span does not cost the sender the rest of its batch.
		spans, rejected, reason := sanitize(spans)
		if rejected > 0 {
			logger.Warn("rejected spans", "count", rejected, "first", reason)
		}

		if len(spans) > 0 {
			switch err := p.Submit(spans, int64(len(body))); {
			case errors.Is(err, ErrQueueFull), errors.Is(err, ErrClosed):
				// 503 + Retry-After tells OTLP exporters to back off and resend.
				logger.Warn("rejecting export", "spans", len(spans), "reason", err)
				w.Header().Set("Retry-After", "1")
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			case err != nil:
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		writeResponse(w, mediaType, rejected, reason)
	})
	return mux
}

// writeResponse answers in the client's encoding, as OTLP/HTTP requires,
// with partial_success when spans were rejected.
func writeResponse(w http.ResponseWriter, mediaType string, rejected int, reason string) {
	if mediaType == "application/x-protobuf" {
		// ExportTraceServiceResponse { ExportTracePartialSuccess partial_success = 1; }
		// ExportTracePartialSuccess { int64 rejected_spans = 1; string error_message = 2; }
		var out []byte
		if rejected > 0 {
			var ps []byte
			ps = protowire.AppendTag(ps, 1, protowire.VarintType)
			ps = protowire.AppendVarint(ps, uint64(rejected))
			ps = protowire.AppendTag(ps, 2, protowire.BytesType)
			ps = protowire.AppendString(ps, reason)
			out = protowire.AppendTag(out, 1, protowire.BytesType)
			out = protowire.AppendBytes(out, ps)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
		return
	}
	resp := map[string]any{}
	if rejected > 0 {
		resp["partialSuccess"] = map[string]any{
			"rejectedSpans": strconv.Itoa(rejected), // int64 is a string in OTLP/JSON
			"errorMessage":  reason,
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func readBody(r *http.Request) ([]byte, error) {
	var src io.Reader = r.Body
	switch r.Header.Get("Content-Encoding") {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		src = gz
	default:
		return nil, errors.New("unsupported Content-Encoding")
	}
	body, err := io.ReadAll(io.LimitReader(src, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("request body too large")
	}
	return body, nil
}
