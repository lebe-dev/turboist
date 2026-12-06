package config

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/lebe-dev/turboist/internal/auth"
)

type Config struct {
	Timezone string             `yaml:"timezone"`
	Weekly   WeeklyConfig       `yaml:"weekly"`
	Backlog  BacklogConfig      `yaml:"backlog"`
	Inbox    InboxConfig        `yaml:"inbox"`
	DayParts map[string]DayPart `yaml:"day-parts"`

	Location *time.Location `yaml:"-"`
}

type WeeklyConfig struct {
	Limit int `yaml:"limit"`
}

type BacklogConfig struct {
	Limit int `yaml:"limit"`
}

type InboxConfig struct {
	WarnThreshold int          `yaml:"warn-threshold"`
	OverflowTask  OverflowTask `yaml:"overflow-task"`
}

type OverflowTask struct {
	Title    string `yaml:"title"`
	Priority string `yaml:"priority"`
}

type DayPart struct {
	Start int `yaml:"start"`
	End   int `yaml:"end"`
}

var validPriorities = map[string]struct{}{
	"high": {}, "medium": {}, "low": {}, "no-priority": {},
}

// defaultCalendarCacheTTL is the server-side TTL for cached calendar events
// when CALENDAR_CACHE_TTL is unset.
//
// Ten minutes rather than a couple: the day/week views reload their calendar
// events on every catch-up refetch, and on mobile that means an outbound
// request to Google each time the phone is unlocked and the SSE stream
// reconnects. Calendar events are not latency-critical, and
// POST /api/v1/calendars/google/sync forces a refresh when one is wanted.
const defaultCalendarCacheTTL = 10 * time.Minute

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) Validate() error {
	if c.Timezone == "" {
		return fmt.Errorf("config: timezone is required")
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return fmt.Errorf("config: invalid timezone %q: %w", c.Timezone, err)
	}
	c.Location = loc

	if c.Weekly.Limit <= 0 {
		return fmt.Errorf("config: weekly.limit must be > 0")
	}
	if c.Backlog.Limit <= 0 {
		return fmt.Errorf("config: backlog.limit must be > 0")
	}
	if c.Inbox.WarnThreshold <= 0 {
		return fmt.Errorf("config: inbox.warn-threshold must be > 0")
	}
	if c.Inbox.OverflowTask.Title == "" {
		return fmt.Errorf("config: inbox.overflow-task.title is required")
	}
	if _, ok := validPriorities[c.Inbox.OverflowTask.Priority]; !ok {
		return fmt.Errorf("config: inbox.overflow-task.priority %q is not a valid priority", c.Inbox.OverflowTask.Priority)
	}

	if err := validateDayParts(c.DayParts); err != nil {
		return err
	}

	return nil
}

func validateDayParts(parts map[string]DayPart) error {
	if len(parts) == 0 {
		return fmt.Errorf("config: day-parts must not be empty")
	}
	type interval struct {
		name       string
		start, end int
	}
	intervals := make([]interval, 0, len(parts))
	for name, p := range parts {
		if p.Start < 0 || p.Start > 24 || p.End < 0 || p.End > 24 {
			return fmt.Errorf("config: day-parts.%s out of [0,24]", name)
		}
		if p.Start >= p.End {
			return fmt.Errorf("config: day-parts.%s start must be < end", name)
		}
		intervals = append(intervals, interval{name, p.Start, p.End})
	}
	for i := 0; i < len(intervals); i++ {
		for j := i + 1; j < len(intervals); j++ {
			a, b := intervals[i], intervals[j]
			if a.start < b.end && b.start < a.end {
				return fmt.Errorf("config: day-parts %s and %s overlap", a.name, b.name)
			}
		}
	}
	return nil
}

type Env struct {
	Bind          string
	LogLevel      string
	BaseURL       string
	JWTSecret     string
	APITokenSalt  string
	TOTPSecretKey string
	DataPath      string
	Argon2Params  auth.Argon2Params

	// Passkeys (WebAuthn). Both are derived from BASE_URL when unset:
	// WebAuthnRPID becomes its host and WebAuthnOrigins its scheme+host+port.
	// Override WEBAUTHN_RP_ID only to bind credentials to a parent domain, and
	// WEBAUTHN_ORIGINS (comma-separated) to allow extra origins — notably the
	// Android app's "android:apk-key-hash:<sha256>" origin. Credentials are
	// bound to the RP ID: changing it invalidates every registered passkey.
	WebAuthnRPID    string
	WebAuthnOrigins []string

	// WellKnownPath optionally points at a directory served under
	// /.well-known/. Used to publish `apple-app-site-association` and
	// `assetlinks.json`, which the native apps need before the OS will let them
	// use this domain's passkeys. Empty leaves the route unmounted.
	WellKnownPath string

	// CalendarCacheTTL is the server-side TTL for cached Google Calendar events,
	// parsed from CALENDAR_CACHE_TTL (Go duration, e.g. "30s", "2m"). A shorter
	// value reduces staleness after editing events at the cost of more API calls.
	CalendarCacheTTL time.Duration

	// Sentry error reporting. All optional; a blank DSN disables that side.
	// SentryDSN drives backend reporting; SentryFrontendDSN is served to the
	// browser via GET /api/config (so it is never baked into the static bundle);
	// SentryEnvironment is shared by both planes.
	SentryDSN         string
	SentryFrontendDSN string
	SentryEnvironment string

	// InboxProcessing configures the background job that files Inbox tasks into
	// projects through an OpenAI-compatible LLM. Off unless explicitly enabled.
	InboxProcessing InboxProcessing

	// LinkTitles configures the link-title job's optional rendering fallback.
	// The feature itself is switched on in the settings UI.
	LinkTitles LinkTitles

	// MCPEnabled controls the MCP endpoint. Opt-in: default false.
	MCPEnabled bool
}

// LinkTitles is the env-sourced part of the link-title job: an external
// "URL → Markdown" service asked for pages the server cannot read itself.
type LinkTitles struct {
	// RendererURL is a URL template; {url} is replaced by the link, and when the
	// placeholder is absent the link is appended (https://markdown.new/).
	// Empty disables the fallback.
	RendererURL     string
	RendererTimeout time.Duration
}

const defaultLinkTitlesRendererTimeout = 30 * time.Second

// InboxProcessing is the env-sourced configuration of the LLM Inbox triage job.
// The API key never leaves the server: it is neither logged nor returned by any
// endpoint.
type InboxProcessing struct {
	Enabled    bool
	Interval   time.Duration
	APIURL     string
	APIKey     string
	Model      string
	BatchLimit int
	Timeout    time.Duration
}

const (
	defaultInboxProcessingInterval   = 3 * time.Minute
	minInboxProcessingInterval       = 30 * time.Second
	defaultInboxProcessingAPIURL     = "https://openrouter.ai/api/v1"
	defaultInboxProcessingBatchLimit = 10
	maxInboxProcessingBatchLimit     = 100
	defaultInboxProcessingTimeout    = 60 * time.Second
)

func LoadEnv() (*Env, error) {
	e := &Env{
		Bind:          os.Getenv("BIND"),
		LogLevel:      os.Getenv("LOG_LEVEL"),
		BaseURL:       os.Getenv("BASE_URL"),
		JWTSecret:     os.Getenv("JWT_SECRET"),
		APITokenSalt:  os.Getenv("API_TOKEN_SALT"),
		TOTPSecretKey: os.Getenv("TOTP_SECRET_KEY"),
		DataPath:      os.Getenv("DATA_PATH"),
		WebAuthnRPID:  os.Getenv("WEBAUTHN_RP_ID"),
		WellKnownPath: os.Getenv("WELL_KNOWN_PATH"),

		SentryDSN:         os.Getenv("SENTRY_DSN"),
		SentryFrontendDSN: os.Getenv("SENTRY_FRONTEND_DSN"),
		SentryEnvironment: os.Getenv("SENTRY_ENVIRONMENT"),
	}
	if e.LogLevel == "" {
		e.LogLevel = "info"
	}
	if e.DataPath == "" {
		e.DataPath = "data/turboist.db"
	}
	if e.Bind == "" {
		return nil, fmt.Errorf("env: BIND is required")
	}
	if e.BaseURL == "" {
		return nil, fmt.Errorf("env: BASE_URL is required")
	}
	if e.JWTSecret == "" {
		return nil, fmt.Errorf("env: JWT_SECRET is required")
	}
	if len(e.JWTSecret) < 32 {
		return nil, fmt.Errorf("env: JWT_SECRET must be at least 32 bytes")
	}
	if e.APITokenSalt == "" {
		return nil, fmt.Errorf("env: API_TOKEN_SALT is required")
	}
	if len(e.APITokenSalt) < 32 {
		return nil, fmt.Errorf("env: API_TOKEN_SALT must be at least 32 bytes")
	}
	if e.TOTPSecretKey != "" && len(e.TOTPSecretKey) < 32 {
		return nil, fmt.Errorf("env: TOTP_SECRET_KEY must be at least 32 bytes")
	}
	argon2Params, err := loadArgon2Params()
	if err != nil {
		return nil, err
	}
	e.Argon2Params = argon2Params

	ttl, err := loadCalendarCacheTTL()
	if err != nil {
		return nil, err
	}
	e.CalendarCacheTTL = ttl

	if err := e.applyWebAuthnDefaults(); err != nil {
		return nil, err
	}

	inboxProcessing, err := loadInboxProcessing()
	if err != nil {
		return nil, err
	}
	e.InboxProcessing = inboxProcessing

	linkTitles, err := loadLinkTitles()
	if err != nil {
		return nil, err
	}
	e.LinkTitles = linkTitles

	if v := os.Getenv("MCP_ENABLED"); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("env: MCP_ENABLED must be a boolean")
		}
		e.MCPEnabled = enabled
	}

	return e, nil
}

// loadLinkTitles reads the LINK_TITLES_* variables.
func loadLinkTitles() (LinkTitles, error) {
	lt := LinkTitles{
		RendererURL:     strings.TrimSpace(os.Getenv("LINK_TITLES_RENDERER_URL")),
		RendererTimeout: defaultLinkTitlesRendererTimeout,
	}
	if lt.RendererURL != "" {
		u, err := url.Parse(strings.ReplaceAll(lt.RendererURL, "{url}", ""))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return lt, fmt.Errorf("env: LINK_TITLES_RENDERER_URL must be an http(s) URL, e.g. \"https://markdown.new/\"")
		}
	}
	if v := os.Getenv("LINK_TITLES_RENDERER_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return lt, fmt.Errorf("env: LINK_TITLES_RENDERER_TIMEOUT must be a positive duration (e.g. \"30s\")")
		}
		lt.RendererTimeout = d
	}
	return lt, nil
}

// loadInboxProcessing reads the INBOX_PROCESSING_* variables. Enabling the job
// without a key or a model is a startup error rather than a silent no-op: the
// operator explicitly asked for the feature.
func loadInboxProcessing() (InboxProcessing, error) {
	ip := InboxProcessing{
		Interval:   defaultInboxProcessingInterval,
		APIURL:     defaultInboxProcessingAPIURL,
		APIKey:     strings.TrimSpace(os.Getenv("INBOX_PROCESSING_API_KEY")),
		Model:      strings.TrimSpace(os.Getenv("INBOX_PROCESSING_MODEL")),
		BatchLimit: defaultInboxProcessingBatchLimit,
		Timeout:    defaultInboxProcessingTimeout,
	}
	if v := os.Getenv("INBOX_PROCESSING_ENABLED"); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_ENABLED must be a boolean")
		}
		ip.Enabled = enabled
	}
	if v := os.Getenv("INBOX_PROCESSING_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_INTERVAL must be a valid duration (e.g. \"3m\"): %w", err)
		}
		if d < minInboxProcessingInterval {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_INTERVAL must be at least %s", minInboxProcessingInterval)
		}
		ip.Interval = d
	}
	if v := strings.TrimSpace(os.Getenv("INBOX_PROCESSING_API_URL")); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_API_URL must be an absolute http(s) URL")
		}
		ip.APIURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("INBOX_PROCESSING_BATCH_LIMIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxInboxProcessingBatchLimit {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_BATCH_LIMIT must be an integer between 1 and %d", maxInboxProcessingBatchLimit)
		}
		ip.BatchLimit = n
	}
	if v := os.Getenv("INBOX_PROCESSING_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_TIMEOUT must be a valid duration (e.g. \"60s\"): %w", err)
		}
		if d <= 0 {
			return ip, fmt.Errorf("env: INBOX_PROCESSING_TIMEOUT must be a positive duration")
		}
		ip.Timeout = d
	}
	if !ip.Enabled {
		return ip, nil
	}
	if ip.APIKey == "" {
		return ip, fmt.Errorf("env: INBOX_PROCESSING_API_KEY is required when INBOX_PROCESSING_ENABLED=true")
	}
	if ip.Model == "" {
		return ip, fmt.Errorf("env: INBOX_PROCESSING_MODEL is required when INBOX_PROCESSING_ENABLED=true")
	}
	return ip, nil
}

// applyWebAuthnDefaults derives the Relying Party ID and the allowed origin
// list from BASE_URL, keeping passkeys working with no extra configuration on a
// standard single-domain install.
func (e *Env) applyWebAuthnDefaults() error {
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("env: BASE_URL must be an absolute URL to derive passkey settings")
	}
	if e.WebAuthnRPID == "" {
		e.WebAuthnRPID = u.Hostname()
	}
	origins := []string{u.Scheme + "://" + u.Host}
	for _, raw := range strings.Split(os.Getenv("WEBAUTHN_ORIGINS"), ",") {
		origin := strings.TrimSpace(raw)
		if origin == "" || slices.Contains(origins, origin) {
			continue
		}
		origins = append(origins, origin)
	}
	e.WebAuthnOrigins = origins
	return nil
}

func loadCalendarCacheTTL() (time.Duration, error) {
	v := os.Getenv("CALENDAR_CACHE_TTL")
	if v == "" {
		return defaultCalendarCacheTTL, nil
	}
	ttl, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("env: CALENDAR_CACHE_TTL must be a valid duration (e.g. \"30s\", \"2m\"): %w", err)
	}
	if ttl <= 0 {
		return 0, fmt.Errorf("env: CALENDAR_CACHE_TTL must be a positive duration")
	}
	return ttl, nil
}

func loadArgon2Params() (auth.Argon2Params, error) {
	p := auth.DefaultArgon2Params()

	if v := os.Getenv("ARGON2_MEMORY_KIB"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 {
			return p, fmt.Errorf("env: ARGON2_MEMORY_KIB must be a positive integer")
		}
		p.Memory = uint32(n)
	}
	if v := os.Getenv("ARGON2_TIME"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 {
			return p, fmt.Errorf("env: ARGON2_TIME must be a positive integer")
		}
		p.Time = uint32(n)
	}
	if v := os.Getenv("ARGON2_THREADS"); v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil || n == 0 {
			return p, fmt.Errorf("env: ARGON2_THREADS must be a positive integer (1-255)")
		}
		p.Threads = uint8(n)
	}

	return p, nil
}
