// Package mcpserver exposes the HTTP API to Model Context Protocol clients.
package mcpserver

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/swaggest/jsonschema-go"

	"github.com/lebe-dev/turboist/internal/httpapi/openapi"
)

// openAPIDocumentPath publishes the OpenAPI document. An MCP tool for it would
// only let a client fetch what the catalog already describes.
const openAPIDocumentPath = "/api/v1/openapi.json"

// Tool describes one API operation as an MCP tool.
type Tool struct {
	// Name is the stable snake_case name clients call.
	Name string
	// Description carries the operation summary and description, followed by
	// the HTTP method and path.
	Description string
	// InputSchema is a JSON Schema object. Path parameters, query parameters
	// and body fields are flattened into one properties object.
	InputSchema json.RawMessage
	// Method and Path identify the HTTP request the tool performs. Path keeps
	// the router's own `:param` syntax.
	Method string
	Path   string
	// Scopes are the API token scopes required by the operation.
	Scopes []string
	// PathParams names the route placeholders in path order.
	PathParams []string
	// QueryParams names the query parameters.
	QueryParams []string
	// BodyFields names the top-level JSON body fields. It is empty for an
	// open-map body whose keys are the arguments themselves.
	BodyFields []string
	// BodyIsOpenMap is true when the body is a free-form object. With no path
	// or query parameters the arguments object is the body; otherwise the body
	// sits under a single "body" property.
	BodyIsOpenMap bool
	// HasBody is true when the operation accepts a JSON body.
	HasBody bool
}

// Catalog is the immutable set of tools built from the operation table.
type Catalog struct {
	tools  []Tool
	byName map[string]int
}

// BuildCatalog turns the AuthAPI operations into MCP tools. The document route
// itself, JWT-only operations and public operations are left out. It fails on a
// duplicate or malformed tool name and on a property-name collision, so a new
// route cannot silently produce an ambiguous tool.
func BuildCatalog(ops []openapi.Operation) (*Catalog, error) {
	filtered := make([]openapi.Operation, 0, len(ops))
	for _, op := range ops {
		if op.Auth != openapi.AuthAPI || op.Path == openAPIDocumentPath {
			continue
		}
		filtered = append(filtered, op)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Path != filtered[j].Path {
			return filtered[i].Path < filtered[j].Path
		}
		return filtered[i].Method < filtered[j].Method
	})

	r := newReflector(filtered)
	c := &Catalog{byName: make(map[string]int, len(filtered))}
	for _, op := range filtered {
		name := toolName(op.Method, op.Path)
		if !toolNamePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid tool name %q for %s %s", name, op.Method, op.Path)
		}
		if _, ok := c.byName[name]; ok {
			return nil, fmt.Errorf("duplicate tool name %q for %s %s", name, op.Method, op.Path)
		}

		tool, err := buildTool(r, op)
		if err != nil {
			return nil, fmt.Errorf("tool %q (%s %s): %w", name, op.Method, op.Path, err)
		}
		c.byName[name] = len(c.tools)
		c.tools = append(c.tools, tool)
	}
	return c, nil
}

// Tools returns the catalog in path and method order.
func (c *Catalog) Tools() []Tool {
	return append([]Tool(nil), c.tools...)
}

// Len reports how many tools the catalog holds.
func (c *Catalog) Len() int {
	return len(c.tools)
}

// Lookup returns the tool with the given name.
func (c *Catalog) Lookup(name string) (Tool, bool) {
	i, ok := c.byName[name]
	if !ok {
		return Tool{}, false
	}
	return c.tools[i], true
}

var toolNamePattern = regexp.MustCompile(`^[a-z0-9_]+$`)

// toolName derives a stable name from the method and path:
// GET /api/v1/tasks/:id -> get_tasks_id.
func toolName(method, path string) string {
	raw := strings.ToLower(method) + "_" + strings.TrimPrefix(path, "/api/v1")
	raw = strings.ReplaceAll(raw, ":", "")
	raw = strings.ReplaceAll(raw, "?", "")

	var b strings.Builder
	underscore := false
	for _, r := range raw {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			underscore = false
			continue
		}
		if !underscore {
			b.WriteByte('_')
			underscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func buildTool(r *jsonschema.Reflector, op openapi.Operation) (Tool, error) {
	pathParams := pathParamNames(op.Path)
	binding, err := buildInput(r, op, pathParams)
	if err != nil {
		return Tool{}, err
	}
	return Tool{
		Name:          toolName(op.Method, op.Path),
		Description:   toolDescription(op),
		InputSchema:   binding.schema,
		Method:        op.Method,
		Path:          op.Path,
		Scopes:        append([]string(nil), op.Scopes...),
		PathParams:    pathParams,
		QueryParams:   binding.queryParams,
		BodyFields:    binding.bodyFields,
		BodyIsOpenMap: binding.openMap,
		HasBody:       op.Request != nil,
	}, nil
}

func toolDescription(op openapi.Operation) string {
	parts := make([]string, 0, 3)
	if op.Summary != "" {
		parts = append(parts, op.Summary)
	}
	if op.Description != "" {
		parts = append(parts, op.Description)
	}
	parts = append(parts, op.Method+" "+op.Path)

	return strings.Join(parts, "\n\n")
}

// pathParamNames lists the route placeholders in order.
func pathParamNames(path string) []string {
	var names []string
	for _, seg := range strings.Split(path, "/") {
		if !strings.HasPrefix(seg, ":") {
			continue
		}
		names = append(names, strings.TrimSuffix(seg[1:], "?"))
	}
	return names
}
