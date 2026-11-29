package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestSentryEnvelopeEndpoint(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
		want string
		ok   bool
	}{
		{
			name: "hosted project",
			dsn:  "https://public@o1.ingest.example.com/42",
			want: "https://o1.ingest.example.com/42/envelope/?sentry_key=public&sentry_version=7",
			ok:   true,
		},
		{
			name: "path prefix",
			dsn:  "https://public@example.com/sentry/42",
			want: "https://example.com/sentry/42/envelope/?sentry_key=public&sentry_version=7",
			ok:   true,
		},
		{name: "empty", dsn: "", ok: false},
		{name: "no key", dsn: "https://example.com/42", ok: false},
		{name: "no project", dsn: "https://public@example.com", ok: false},
		{name: "unsupported scheme", dsn: "ftp://public@example.com/42", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := sentryEnvelopeEndpoint(tt.dsn)
			if ok != tt.ok {
				t.Fatalf("ok: got %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Fatalf("endpoint: got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSentryTunnelForwardsEnvelope(t *testing.T) {
	var (
		path        string
		query       string
		contentType string
		body        string
	)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		query = r.URL.RawQuery
		contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	dsn := strings.Replace(target.URL, "http://", "http://public@", 1) + "/42"
	app := fiber.New()
	app.Post("/api/sentry-tunnel", sentryTunnelHandler(dsn))

	envelope := `{"event_id":"abc"}` + "\n" + `{"type":"event"}`
	resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/sentry-tunnel", strings.NewReader(envelope)))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status: got %d, want 204", resp.StatusCode)
	}
	if path != "/42/envelope/" {
		t.Errorf("path: got %q, want /42/envelope/", path)
	}
	if !strings.Contains(query, "sentry_key=public") || !strings.Contains(query, "sentry_version=7") {
		t.Errorf("query: got %q", query)
	}
	if contentType != "application/x-sentry-envelope" {
		t.Errorf("content type: got %q", contentType)
	}
	if body != envelope {
		t.Errorf("body: got %q, want %q", body, envelope)
	}
}

func TestSentryTunnelRejectsOversizedEnvelope(t *testing.T) {
	app := fiber.New()
	app.Post("/api/sentry-tunnel", sentryTunnelHandler("https://public@example.com/42"))

	body := strings.Repeat("x", sentryTunnelMaxEnvelope+1)
	resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/sentry-tunnel", strings.NewReader(body)))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status: got %d, want 413", resp.StatusCode)
	}
}

func TestSentryTunnelIsAbsentWithoutDSN(t *testing.T) {
	app := fiber.New()
	app.Post("/api/sentry-tunnel", sentryTunnelHandler(""))

	resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/sentry-tunnel", strings.NewReader("x")))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status: got %d, want 404", resp.StatusCode)
	}
}
