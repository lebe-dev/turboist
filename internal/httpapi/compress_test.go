package httpapi_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/httpapi"
)

// A JSON-sized body: large enough that compressing it is worth the bytes.
var compressibleBody = strings.Repeat(`{"title":"compress me","status":"open"},`, 500)

func newCompressApp(t *testing.T) *fiber.App {
	t.Helper()
	app := httpapi.NewApp(httpapi.Deps{})
	app.Get("/api/v1/tasks/week", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		return c.SendString(compressibleBody)
	})
	app.Get("/api/v1/events", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, "text/event-stream")
		return c.SendString(compressibleBody)
	})
	app.Post("/api/mcp", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		return c.SendString(compressibleBody)
	})
	return app
}

// Responses leave the server compressed for a client that accepts it: the SPA is
// used mostly from a phone, and an aggregate like /api/v1/config runs to
// megabytes of JSON on a large workspace.
func TestNewApp_CompressesResponses(t *testing.T) {
	app := newCompressApp(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/week", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp := doRequest(t, app, req)
	raw := readBody(t, resp)

	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding: got %q, want gzip", got)
	}
	if len(raw) >= len(compressibleBody) {
		t.Fatalf("body not smaller after compression: %d >= %d", len(raw), len(compressibleBody))
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	if string(plain) != compressibleBody {
		t.Fatal("decompressed body differs from the original")
	}
}

func TestNewApp_LeavesUncompressedWithoutAcceptEncoding(t *testing.T) {
	app := newCompressApp(t)

	resp := doRequest(t, app, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/week", nil))
	body := readBody(t, resp)

	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding: got %q, want none", got)
	}
	if string(body) != compressibleBody {
		t.Fatal("body changed for a client that accepts no encoding")
	}
}

// The SSE stream must never be compressed: a compressor buffers its output, so
// events would sit in the buffer instead of reaching the browser as they happen.
func TestNewApp_DoesNotCompressEventStream(t *testing.T) {
	app := newCompressApp(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	resp := doRequest(t, app, req)
	body := readBody(t, resp)

	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding on the event stream: got %q, want none", got)
	}
	if string(body) != compressibleBody {
		t.Fatal("event stream body changed")
	}
}

// MCP responses bypass the compressor too: Streamable HTTP may stream a JSON-RPC
// response, and a compressor would hold it in its buffer. The exclusion is by
// path, so it applies whatever content type the handler sets.
func TestNewApp_DoesNotCompressMCP(t *testing.T) {
	app := newCompressApp(t)

	req := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Accept-Encoding", "gzip, br")
	req.Header.Set("Content-Type", fiber.MIMEApplicationJSON)
	resp := doRequest(t, app, req)
	body := readBody(t, resp)

	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding on an MCP response: got %q, want none", got)
	}
	if string(body) != compressibleBody {
		t.Fatal("MCP response body changed")
	}
}
