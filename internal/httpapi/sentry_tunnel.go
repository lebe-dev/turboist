package httpapi

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/logging"
)

const (
	// sentryTunnelMaxEnvelope bounds what an unauthenticated caller can make
	// the server forward. Sentry envelopes carrying one event are far smaller.
	sentryTunnelMaxEnvelope = 1 << 20
	sentryTunnelTimeout     = 5 * time.Second
)

var sentryTunnelClient = &http.Client{Timeout: sentryTunnelTimeout}

// sentryTunnelHandler forwards a Sentry envelope posted by a client to the
// configured frontend DSN. The desktop webview cannot reach Sentry directly
// (its content security policy is same-origin), so the SPA posts the envelope
// to its own server and the server relays it. An empty or invalid DSN leaves
// the route answering 404.
func sentryTunnelHandler(dsn string) fiber.Handler {
	endpoint, ok := sentryEnvelopeEndpoint(dsn)
	if !ok {
		return func(c fiber.Ctx) error {
			return c.SendStatus(fiber.StatusNotFound)
		}
	}
	return func(c fiber.Ctx) error {
		body := c.Body()
		if len(body) == 0 {
			return ErrValidation("empty error envelope")
		}
		if len(body) > sentryTunnelMaxEnvelope {
			return c.SendStatus(fiber.StatusRequestEntityTooLarge)
		}
		req, err := http.NewRequestWithContext(c.Context(), http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			logging.FromContext(c.Context()).Warn("sentry tunnel request", "error", err)
			return c.SendStatus(fiber.StatusNoContent)
		}
		req.Header.Set("Content-Type", "application/x-sentry-envelope")

		resp, err := sentryTunnelClient.Do(req)
		if err != nil {
			logging.FromContext(c.Context()).Warn("sentry tunnel unavailable", "error", err)
			return c.SendStatus(fiber.StatusNoContent)
		}
		defer logging.LogClose(c.Context(), "sentry tunnel response", resp.Body)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

		if resp.StatusCode == http.StatusTooManyRequests {
			return c.SendStatus(fiber.StatusTooManyRequests)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			logging.FromContext(c.Context()).Warn("sentry tunnel rejected envelope", "status", resp.StatusCode)
		}
		return c.SendStatus(fiber.StatusNoContent)
	}
}

// sentryEnvelopeEndpoint turns a DSN into the envelope ingest URL.
func sentryEnvelopeEndpoint(dsn string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	project := strings.Trim(u.Path, "/")
	if project == "" || u.User == nil || u.User.Username() == "" {
		return "", false
	}
	query := url.Values{
		"sentry_version": {"7"},
		"sentry_key":     {u.User.Username()},
	}
	return fmt.Sprintf("%s://%s/%s/envelope/?%s", u.Scheme, u.Host, project, query.Encode()), true
}
