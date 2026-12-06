package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/valyala/fasthttp"
)

const (
	dispatchHost       = "mcp.internal"
	dispatchRemoteHost = "127.0.0.1"
	contentTypeJSON    = "application/json"
	okBody             = `{"ok":true}`
)

// Dispatcher runs tool calls through the mounted API handler without a network
// round trip.
type Dispatcher struct {
	catalog *Catalog
	handler func() fasthttp.RequestHandler

	once sync.Once
	h    fasthttp.RequestHandler
}

// Call is one tool invocation. Args are the flattened tool arguments, as sent
// by the MCP client.
type Call struct {
	Tool          Tool
	Args          map[string]json.RawMessage
	Authorization string
	RequestID     string
}

// Result is the API response to a tool call. IsError reports a 4xx or 5xx
// response; its body is the API error envelope, unchanged.
type Result struct {
	Status  int
	Body    []byte
	IsError bool
}

// NewDispatcher builds a dispatcher over cat. handler is invoked once, on the
// first dispatch, so it can return app.Handler() after every route, including
// the SPA catch-all, has been registered.
func NewDispatcher(cat *Catalog, handler func() fasthttp.RequestHandler) *Dispatcher {
	return &Dispatcher{catalog: cat, handler: handler}
}

// Dispatch performs the HTTP request the tool describes and returns its
// response. An error is returned only when the request cannot be built or run;
// API failures are Results with IsError set.
func (d *Dispatcher) Dispatch(ctx context.Context, call Call) (Result, error) {
	if d == nil || d.catalog == nil {
		return Result{}, errors.New("mcpserver: dispatcher has no catalog")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	handler := d.requestHandler()
	if handler == nil {
		return Result{}, errors.New("mcpserver: no API handler")
	}

	target, err := buildTarget(call.Tool, call.Args)
	if err != nil {
		return Result{}, err
	}
	body, err := buildBody(call.Tool, call.Args)
	if err != nil {
		return Result{}, err
	}

	var req fasthttp.Request
	req.Header.SetMethod(strings.ToUpper(call.Tool.Method))
	req.SetRequestURI(target)
	req.Header.SetHost(dispatchHost)
	if call.Authorization != "" {
		req.Header.Set(fasthttp.HeaderAuthorization, call.Authorization)
	}
	if call.RequestID != "" {
		req.Header.Set("X-Request-ID", call.RequestID)
	}
	if body != nil {
		req.Header.SetContentType(contentTypeJSON)
		req.SetBody(body)
	}

	var fctx fasthttp.RequestCtx
	fctx.Init(&req, dispatchRemoteAddr(), discardLogger{})
	handler(&fctx)

	status := fctx.Response.StatusCode()
	result := Result{
		Status:  status,
		Body:    append([]byte{}, fctx.Response.Body()...),
		IsError: status >= 400,
	}
	if status >= 200 && status < 300 && len(result.Body) == 0 {
		result.Body = []byte(okBody)
	}
	return result, nil
}

func (d *Dispatcher) requestHandler() fasthttp.RequestHandler {
	d.once.Do(func() {
		if d.handler != nil {
			d.h = d.handler()
		}
	})
	return d.h
}

// buildTarget builds the origin-form request URI from the path placeholders
// and the query parameters present in args.
func buildTarget(tool Tool, args map[string]json.RawMessage) (string, error) {
	path, err := buildPath(tool, args)
	if err != nil {
		return "", err
	}
	query, err := buildQuery(tool, args)
	if err != nil {
		return "", err
	}
	if query == "" {
		return path, nil
	}
	return path + "?" + query, nil
}

func buildPath(tool Tool, args map[string]json.RawMessage) (string, error) {
	escaped := make(map[string]string, len(tool.PathParams))
	for _, name := range tool.PathParams {
		raw, ok := args[name]
		if !ok || isJSONNull(raw) {
			return "", fmt.Errorf("mcpserver: missing path parameter %q", name)
		}
		value, ok := scalarText(raw)
		if !ok {
			return "", fmt.Errorf("mcpserver: path parameter %q is not a scalar", name)
		}
		escaped[name] = url.PathEscape(value)
	}

	segments := strings.Split(tool.Path, "/")
	for i, segment := range segments {
		if !strings.HasPrefix(segment, ":") {
			continue
		}
		name := strings.TrimSuffix(segment[1:], "?")
		value, ok := escaped[name]
		if !ok {
			return "", fmt.Errorf("mcpserver: route placeholder %q is not a path parameter", name)
		}
		segments[i] = value
	}
	return strings.Join(segments, "/"), nil
}

func buildQuery(tool Tool, args map[string]json.RawMessage) (string, error) {
	var query url.Values
	for _, name := range tool.QueryParams {
		raw, ok := args[name]
		if !ok || isJSONNull(raw) {
			continue
		}
		value, ok := scalarText(raw)
		if !ok {
			return "", fmt.Errorf("mcpserver: query parameter %q is not a scalar", name)
		}
		if query == nil {
			query = make(url.Values, len(tool.QueryParams))
		}
		query.Set(name, value)
	}
	if query == nil {
		return "", nil
	}
	return query.Encode(), nil
}

// buildBody returns the JSON body to send, or nil when the tool has no body.
func buildBody(tool Tool, args map[string]json.RawMessage) ([]byte, error) {
	if !tool.HasBody {
		return nil, nil
	}

	if tool.BodyIsOpenMap {
		if len(tool.PathParams) == 0 && len(tool.QueryParams) == 0 {
			if len(args) == 0 {
				return []byte("{}"), nil
			}
			body, err := json.Marshal(args)
			if err != nil {
				return nil, fmt.Errorf("mcpserver: marshal body: %w", err)
			}
			return body, nil
		}
		raw, ok := args["body"]
		if !ok || isJSONNull(raw) {
			return nil, errors.New(`mcpserver: missing body argument "body"`)
		}
		body := bytes.TrimSpace(raw)
		if !json.Valid(body) {
			return nil, errors.New(`mcpserver: body argument "body" is not valid JSON`)
		}
		if body[0] != '{' {
			return nil, errors.New(`mcpserver: body argument "body" is not a JSON object`)
		}
		return body, nil
	}

	fields := make(map[string]json.RawMessage, len(tool.BodyFields))
	for _, name := range tool.BodyFields {
		if raw, ok := args[name]; ok {
			fields[name] = raw
		}
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("mcpserver: marshal body: %w", err)
	}
	return body, nil
}

// scalarText renders a JSON string without its quotes and any other scalar as
// its raw JSON text.
func scalarText(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", false
	}
	switch raw[0] {
	case '"':
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", false
		}
		return value, true
	case '[', '{':
		return "", false
	}
	if !json.Valid(raw) {
		return "", false
	}
	return string(raw), true
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func dispatchRemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP(dispatchRemoteHost), Port: 1}
}

type discardLogger struct{}

func (discardLogger) Printf(string, ...any) {}
