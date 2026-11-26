package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/service/linktitle"
)

const linkPreviewPath = "/api/v1/link-preview"

type linkPreviewBody struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Fallback    bool   `json:"fallback"`
}

// setLinkTitles stores global link-title settings for the test installation.
func setLinkTitles(t *testing.T, e *apiEnv, lt model.LinkTitlesSettings) {
	t.Helper()
	settings, err := e.appSettings.Get(context.Background())
	if err != nil {
		t.Fatalf("get app settings: %v", err)
	}
	settings.LinkTitles = lt
	if err := e.appSettings.Set(context.Background(), settings); err != nil {
		t.Fatalf("set app settings: %v", err)
	}
}

func doPreview(t *testing.T, e *apiEnv, link string) (int, []byte) {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, linkPreviewPath,
		map[string]string{"url": link}))
	return resp.StatusCode, body
}

func TestLinkPreview_ReturnsTemplatedMetadata(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true, Template: "Saved: {title}"})
	e.previewFetch.set(func(_ context.Context, u *url.URL) (linktitle.Page, error) {
		if u.Hostname() != "habr.com" {
			t.Errorf("fetch host = %q, want habr.com", u.Hostname())
		}
		return linktitle.Page{Title: "How WAL works", Description: "A summary", SiteName: "Habr"}, nil
	})

	status, body := doPreview(t, e, "https://habr.com/ru/articles/123/")
	if status != http.StatusOK {
		t.Fatalf("status: got %d; body: %s", status, body)
	}
	var got linkPreviewBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v; body: %s", err, body)
	}
	want := linkPreviewBody{
		URL:         "https://habr.com/ru/articles/123/",
		Title:       "Saved: How WAL works",
		Description: "A summary",
		Fallback:    false,
	}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
}

func TestLinkPreview_UsesDomainRule(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{
		Enabled:  true,
		Template: "Saved: {title}",
		Rules:    []model.LinkTitleRule{{Domain: "github.com", Template: "{title}"}},
	})
	e.previewFetch.set(func(context.Context, *url.URL) (linktitle.Page, error) {
		return linktitle.Page{Title: "Fix the parser"}, nil
	})

	status, body := doPreview(t, e, "https://github.com/lebe-dev/turboist/pull/1")
	if status != http.StatusOK {
		t.Fatalf("status: got %d; body: %s", status, body)
	}
	var got linkPreviewBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v; body: %s", err, body)
	}
	if got.Title != "Fix the parser" {
		t.Errorf("title = %q, want the domain rule without a prefix", got.Title)
	}
}

func TestLinkPreview_FallsBackToHostAndPath(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true, Template: "Saved: {title}"})
	e.previewFetch.set(func(context.Context, *url.URL) (linktitle.Page, error) {
		return linktitle.Page{}, nil
	})

	status, body := doPreview(t, e, "https://example.com/blog/post/")
	if status != http.StatusOK {
		t.Fatalf("status: got %d; body: %s", status, body)
	}
	var got linkPreviewBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v; body: %s", err, body)
	}
	if got.Title != "Saved: example.com/blog/post" || !got.Fallback || got.Description != "" {
		t.Errorf("fallback response = %+v", got)
	}
}

func TestLinkPreview_RejectsUnsafeURLs(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})

	cases := []struct {
		name string
		url  string
	}{
		{"plain http", "http://example.com/post"},
		{"no scheme", "example.com/post"},
		{"javascript", "javascript:alert(1)"},
		{"ipv4 literal", "https://192.168.1.1/post"},
		{"metadata address", "https://169.254.169.254/latest/meta-data/"},
		{"ipv6 literal", "https://[::1]/post"},
		{"decimal ip", "https://2130706433/"},
		{"localhost", "https://localhost/post"},
		{"single label", "https://router/post"},
		{"reserved suffix", "https://printer.local/post"},
		{"internal suffix", "https://metadata.internal/post"},
		{"reserved example tld", "https://foo.example/post"},
		{"non-default port", "https://example.com:8443/post"},
		{"credentials", "https://user:secret@example.com/post"},
		{"space in host", "https://exa mple.com/post"},
		{"underscore in host", "https://exam_ple.com/post"},
		{"leading hyphen", "https://-bad.example.com/post"},
		{"too long", "https://example.com/" + strings.Repeat("a", 2100)},
		{"empty", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := e.previewFetch.count()
			status, body := doPreview(t, e, tc.url)
			if status != http.StatusBadRequest {
				t.Fatalf("status: got %d, want 400; body: %s", status, body)
			}
			if got := parseErr(t, body).Error.Code; got != "validation_failed" {
				t.Errorf("code = %q, want validation_failed", got)
			}
			if after := e.previewFetch.count(); after != before {
				t.Errorf("fetch called %d times for a rejected URL", after-before)
			}
		})
	}
}

func TestLinkPreview_CreatesNoTask(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})

	status, body := doPreview(t, e, "https://example.com/post")
	if status != http.StatusOK {
		t.Fatalf("status: got %d; body: %s", status, body)
	}

	var tasks, queued int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&tasks); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM link_title_queue`).Scan(&queued); err != nil {
		t.Fatalf("count queue: %v", err)
	}
	if tasks != 0 || queued != 0 {
		t.Errorf("preview mutated data: tasks = %d, queued = %d", tasks, queued)
	}
}

func TestLinkPreview_RequiresAuthentication(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})

	req := httptest.NewRequest(http.MethodPost, linkPreviewPath, jsonBody(map[string]string{
		"url": "https://example.com/post",
	}))
	req.Header.Set("Content-Type", "application/json")
	resp, body := doReq(t, e.app, req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401; body: %s", resp.StatusCode, body)
	}
	if got := parseErr(t, body).Error.Code; got != "auth_invalid" {
		t.Errorf("code = %q, want auth_invalid", got)
	}
}

func TestLinkPreview_APITokenScopes(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})

	readToken := issueAPIToken(t, e, "preview-read", []string{auth.ScopeTasksRead})
	resp, body := doReq(t, e.app, tokenReq(http.MethodPost, linkPreviewPath, readToken,
		map[string]string{"url": "https://example.com/post"}))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token: got %d, want 403; body: %s", resp.StatusCode, body)
	}

	writeToken := issueAPIToken(t, e, "preview-write", []string{auth.ScopeTasksWrite})
	resp, body = doReq(t, e.app, tokenReq(http.MethodPost, linkPreviewPath, writeToken,
		map[string]string{"url": "https://example.com/post"}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("write token: got %d, want 200; body: %s", resp.StatusCode, body)
	}
}

func TestLinkPreview_Timeout(t *testing.T) {
	e := setupAPIEnv(t)
	setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})
	e.previewFetch.set(func(ctx context.Context, _ *url.URL) (linktitle.Page, error) {
		<-ctx.Done()
		return linktitle.Page{}, ctx.Err()
	})

	start := time.Now()
	status, body := doPreview(t, e, "https://example.com/slow")
	if status != http.StatusGatewayTimeout {
		t.Fatalf("status: got %d, want 504; body: %s", status, body)
	}
	if got := parseErr(t, body).Error.Code; got != "link_preview_timeout" {
		t.Errorf("code = %q, want link_preview_timeout", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("preview waited %s; the timeout did not bound the request", elapsed)
	}
}

func TestLinkPreview_Unavailable(t *testing.T) {
	t.Run("feature disabled", func(t *testing.T) {
		e := setupAPIEnv(t)
		before := e.previewFetch.count()
		status, body := doPreview(t, e, "https://example.com/post")
		if status != http.StatusServiceUnavailable {
			t.Fatalf("status: got %d, want 503; body: %s", status, body)
		}
		if got := parseErr(t, body).Error.Code; got != "link_preview_unavailable" {
			t.Errorf("code = %q, want link_preview_unavailable", got)
		}
		if after := e.previewFetch.count(); after != before {
			t.Errorf("fetch called while the feature is disabled")
		}
	})

	t.Run("page cannot be read", func(t *testing.T) {
		e := setupAPIEnv(t)
		setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})
		e.previewFetch.set(func(context.Context, *url.URL) (linktitle.Page, error) {
			return linktitle.Page{}, &linktitle.FetchError{Err: errors.New("status 404")}
		})
		status, body := doPreview(t, e, "https://example.com/missing")
		if status != http.StatusServiceUnavailable {
			t.Fatalf("status: got %d, want 503; body: %s", status, body)
		}
		if got := parseErr(t, body).Error.Code; got != "link_preview_unavailable" {
			t.Errorf("code = %q, want link_preview_unavailable", got)
		}
	})

	t.Run("private address", func(t *testing.T) {
		e := setupAPIEnv(t)
		setLinkTitles(t, e, model.LinkTitlesSettings{Enabled: true})
		e.previewFetch.set(func(context.Context, *url.URL) (linktitle.Page, error) {
			return linktitle.Page{}, &linktitle.FetchError{Err: linktitle.ErrBlockedAddress}
		})
		status, body := doPreview(t, e, "https://example.com/private")
		if status != http.StatusServiceUnavailable {
			t.Fatalf("status: got %d, want 503; body: %s", status, body)
		}
		if got := parseErr(t, body).Error.Code; got != "link_preview_unavailable" {
			t.Errorf("code = %q, want link_preview_unavailable", got)
		}
	})
}

func TestPublicConfig_LinkPreviewCapability(t *testing.T) {
	e := setupAPIEnv(t)

	var got struct {
		Capabilities struct {
			LinkPreview bool `json:"linkPreview"`
		} `json:"capabilities"`
	}
	resp, body := doReq(t, e.app, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v; body: %s", err, body)
	}
	if !got.Capabilities.LinkPreview {
		t.Error("capabilities.linkPreview: got false, want true")
	}
}
