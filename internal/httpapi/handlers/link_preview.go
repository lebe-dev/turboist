package handlers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service/linktitle"
)

const (
	opLinkPreview = "handler.LinkPreview.Preview"
	// previewTimeout bounds the wait for a page so quick add can stop showing
	// its loading state and save the link as typed.
	previewTimeout = 5 * time.Second
	// previewDefaultLocale stands in for a user who never picked a language.
	previewDefaultLocale = "en"
)

// LinkPreviewHandler reads text metadata for a link before a task is created.
//
//	POST /api/v1/link-preview -> title and description suggestions for a URL
//
// The endpoint only reads the linked page. It creates no task, writes no queue
// row and never invokes the configured external renderer: a preview must not
// disclose a link to a third-party service merely because the user is typing
// it. The post-save worker keeps its renderer fallback unchanged.
type LinkPreviewHandler struct {
	settings *repo.AppSettingsRepo
	users    *repo.UserRepo
	fetch    linktitle.PageFetcher
	timeout  time.Duration
}

// NewLinkPreviewHandler builds the preview endpoint. fetch must be a direct
// fetcher, not the worker's renderer chain.
func NewLinkPreviewHandler(
	settings *repo.AppSettingsRepo,
	users *repo.UserRepo,
	fetch linktitle.PageFetcher,
) *LinkPreviewHandler {
	return &LinkPreviewHandler{
		settings: settings,
		users:    users,
		fetch:    fetch,
		timeout:  previewTimeout,
	}
}

// WithTimeout overrides the preview deadline.
func (h *LinkPreviewHandler) WithTimeout(d time.Duration) *LinkPreviewHandler {
	if d > 0 {
		h.timeout = d
	}
	return h
}

// Register wires the route onto the authenticated /api/v1 group. Preview is
// part of composing a task, so it needs the same permission as creating one.
func (h *LinkPreviewHandler) Register(r fiber.Router) {
	r.Post("/link-preview", httpapi.RequireScope("tasks:write"), h.preview)
}

type linkPreviewReq struct {
	URL string `json:"url" required:"true" description:"A public https URL."`
}

type linkPreviewResp struct {
	// URL is the parsed link, echoed so a client can discard a late response
	// after the draft changed.
	URL string `json:"url"`
	// Title is the page title with the configured link-title template applied:
	// the value a save would produce.
	Title string `json:"title"`
	// Description is the page summary only, without the link or the draft text.
	Description string `json:"description"`
	// Fallback is true when the page carried no title and Title is the host and
	// path instead of a page name.
	Fallback bool `json:"fallback"`
}

func (h *LinkPreviewHandler) preview(c fiber.Ctx) error {
	logEntry(c, opLinkPreview)

	var req linkPreviewReq
	if err := c.Bind().JSON(&req); err != nil {
		logValidation(c, opLinkPreview, "invalid body")
		return httpapi.ErrValidation("invalid body")
	}
	u, ok := linktitle.DetectURL(req.URL)
	if !ok {
		logValidation(c, opLinkPreview, "invalid url")
		return httpapi.ErrValidation("url must be a public https link")
	}
	if h.settings == nil || h.fetch == nil {
		return httpapi.ErrLinkPreviewUnavailable()
	}

	ctx := c.Context()
	settings, err := h.settings.Get(ctx)
	if err != nil {
		return httpapi.ErrInternal("read link title settings").WithCause(err)
	}
	if !settings.LinkTitles.Enabled {
		return httpapi.ErrLinkPreviewUnavailable()
	}
	locale := h.locale(c)

	fetchCtx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	page, ferr := h.fetch.Fetch(linktitle.WithAcceptLanguage(fetchCtx, locale), u)
	if ferr != nil {
		logging.FromContext(ctx).InfoContext(ctx, opLinkPreview+": fetch failed",
			slog.String("host", u.Hostname()), slog.String("err", ferr.Error()))
		if errors.Is(ferr, context.DeadlineExceeded) || errors.Is(ferr, context.Canceled) {
			return httpapi.ErrLinkPreviewTimeout()
		}
		return httpapi.ErrLinkPreviewUnavailable()
	}

	title, fallback := page.Title, false
	if title == "" {
		title = linktitle.FallbackTitle(u)
		fallback = true
	}
	return c.JSON(linkPreviewResp{
		URL:         u.String(),
		Title:       linktitle.RenderTitle(linktitle.ResolveTemplate(settings.LinkTitles, u, locale), title, u),
		Description: page.Description,
		Fallback:    fallback,
	})
}

// locale is the language the site should answer in; a missing setting or a
// failed read falls back to English, as the worker does.
func (h *LinkPreviewHandler) locale(c fiber.Ctx) string {
	if h.users == nil {
		return previewDefaultLocale
	}
	settings, err := h.users.GetSettings(c.Context(), httpapi.GetUserID(c))
	if err != nil || settings.Locale == "" {
		return previewDefaultLocale
	}
	return settings.Locale
}
