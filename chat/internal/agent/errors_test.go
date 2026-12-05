package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpstreamErrorExtractsMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.WriteHeader(404)
	rec.WriteString(`{"type":"error","error":{"type":"not_found_error","message":"model: x"},"request_id":"r"}`)
	if got := upstreamError(rec.Result()).Error(); got != "model: x (upstream 404)" {
		t.Errorf("got %q", got)
	}
	rec = httptest.NewRecorder()
	rec.WriteHeader(502)
	rec.WriteString(strings.Repeat("x", 500))
	if got := upstreamError(rec.Result()).Error(); !strings.HasPrefix(got, "upstream error 502: xxx") || len(got) > 260 {
		t.Errorf("fallback not clipped: %d chars", len(got))
	}
	_ = http.StatusOK
}
