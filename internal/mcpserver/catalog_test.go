package mcpserver_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lebe-dev/turboist/internal/httpapi/handlers"
	"github.com/lebe-dev/turboist/internal/httpapi/openapi"
	"github.com/lebe-dev/turboist/internal/mcpserver"
)

func buildCatalog(t *testing.T) *mcpserver.Catalog {
	t.Helper()
	catalog, err := mcpserver.BuildCatalog(handlers.Operations())
	if err != nil {
		t.Fatalf("BuildCatalog: %v", err)
	}
	return catalog
}

func toolKey(method, path string) string { return method + " " + path }

func TestBuildCatalogCoversAuthAPIOperations(t *testing.T) {
	catalog := buildCatalog(t)
	ops := handlers.Operations()

	want := make(map[string]bool)
	for _, op := range ops {
		if op.Auth != openapi.AuthAPI || op.Path == handlers.OpenAPIPath {
			continue
		}
		want[toolKey(op.Method, op.Path)] = true
	}
	if catalog.Len() != len(want) {
		t.Fatalf("tools: got %d, want %d", catalog.Len(), len(want))
	}

	namePattern := regexp.MustCompile(`^[a-z0-9_]+$`)
	names := make(map[string]bool, catalog.Len())
	present := make(map[string]bool, catalog.Len())
	for _, tool := range catalog.Tools() {
		key := toolKey(tool.Method, tool.Path)
		if !want[key] {
			t.Errorf("unexpected tool for %s", key)
		}
		delete(want, key)
		present[key] = true

		if !namePattern.MatchString(tool.Name) {
			t.Errorf("tool name %q does not match %s", tool.Name, namePattern)
		}
		if names[tool.Name] {
			t.Errorf("duplicate tool name %q", tool.Name)
		}
		names[tool.Name] = true
	}
	for key := range want {
		t.Errorf("missing tool for %s", key)
	}

	for _, op := range ops {
		if op.Auth == openapi.AuthAPI && op.Path != handlers.OpenAPIPath {
			continue
		}
		if present[toolKey(op.Method, op.Path)] {
			t.Errorf("tool exposed for excluded operation %s %s", op.Method, op.Path)
		}
	}
}

func TestBuildCatalogIsDeterministic(t *testing.T) {
	first := buildCatalog(t).Tools()
	second := buildCatalog(t).Tools()

	if len(first) != len(second) {
		t.Fatalf("tool count: first %d, second %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Name != second[i].Name {
			t.Fatalf("tool %d name: first %q, second %q", i, first[i].Name, second[i].Name)
		}
		if first[i].Method != second[i].Method || first[i].Path != second[i].Path {
			t.Fatalf("tool %q target changed between builds", first[i].Name)
		}
		if !bytes.Equal(first[i].InputSchema, second[i].InputSchema) {
			t.Fatalf("tool %q schema changed between builds", first[i].Name)
		}
	}
}

func TestCatalogHasNoPropertyCollisions(t *testing.T) {
	catalog := buildCatalog(t)
	for _, tool := range catalog.Tools() {
		seen := make(map[string]string)
		groups := []struct {
			source string
			names  []string
		}{
			{"path", tool.PathParams},
			{"query", tool.QueryParams},
			{"body", tool.BodyFields},
		}
		for _, group := range groups {
			for _, name := range group.names {
				if prev, ok := seen[name]; ok {
					t.Errorf("tool %q: property %q is both %s and %s", tool.Name, name, prev, group.source)
				}
				seen[name] = group.source
			}
		}
	}
}

func TestTaskGetToolSchema(t *testing.T) {
	tool, ok := buildCatalog(t).Lookup("get_tasks_id")
	if !ok {
		t.Fatal("missing tool get_tasks_id")
	}
	if !reflect.DeepEqual(tool.PathParams, []string{"id"}) {
		t.Errorf("path params: got %v, want [id]", tool.PathParams)
	}
	if !slices.Contains(tool.QueryParams, "subtasks") || !slices.Contains(tool.QueryParams, "relations") {
		t.Errorf("query params: got %v", tool.QueryParams)
	}

	schema := decodeSchema(t, tool.InputSchema)
	props := objectAt(t, schema, "properties")

	id := objectAt(t, props, "id")
	if id["type"] != "integer" {
		t.Errorf("id type: got %v, want integer", id["type"])
	}
	assertRequired(t, schema, "id")

	for _, name := range []string{"subtasks", "relations"} {
		prop := objectAt(t, props, name)
		if prop["type"] != "boolean" {
			t.Errorf("%s type: got %v, want boolean", name, prop["type"])
		}
	}
}

func TestTaskPatchToolSchema(t *testing.T) {
	tool, ok := buildCatalog(t).Lookup("patch_tasks_id")
	if !ok {
		t.Fatal("missing tool patch_tasks_id")
	}

	schema := decodeSchema(t, tool.InputSchema)
	assertRequired(t, schema, "id")
	if !slices.Contains(tool.BodyFields, "dueAt") {
		t.Errorf("body fields: got %v, want dueAt", tool.BodyFields)
	}

	props := objectAt(t, schema, "properties")
	for _, name := range []string{"title", "dueAt"} {
		if !isNullable(objectAt(t, props, name)) {
			t.Errorf("%s is not nullable: %v", name, props[name])
		}
	}
}

func TestStatePatchToolIsOpenMap(t *testing.T) {
	tool, ok := buildCatalog(t).Lookup("patch_state")
	if !ok {
		t.Fatal("missing tool patch_state")
	}
	if !tool.BodyIsOpenMap {
		t.Error("BodyIsOpenMap: got false, want true")
	}
	if !tool.HasBody {
		t.Error("HasBody: got false, want true")
	}
	if len(tool.BodyFields) != 0 {
		t.Errorf("body fields: got %v, want none", tool.BodyFields)
	}

	schema := decodeSchema(t, tool.InputSchema)
	if schema["type"] != "object" {
		t.Errorf("type: got %v, want object", schema["type"])
	}
	if schema["additionalProperties"] != true {
		t.Errorf("additionalProperties: got %v, want true", schema["additionalProperties"])
	}
	if len(requiredNames(t, schema)) != 0 {
		t.Errorf("required: got %v, want none", requiredNames(t, schema))
	}
	if _, ok := schema["properties"]; ok {
		t.Errorf("properties: got %v, want none", schema["properties"])
	}
}

func TestBuildCatalogRejectsPropertyCollisions(t *testing.T) {
	type body struct {
		ID string `json:"id"`
	}
	type query struct {
		ID int `query:"id"`
	}

	tests := []struct {
		name    string
		request any
		query   any
	}{
		{name: "body", request: body{}},
		{name: "query", query: query{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := mcpserver.BuildCatalog([]openapi.Operation{{
				Method:  "post",
				Path:    "/api/v1/things/:id",
				Auth:    openapi.AuthAPI,
				Summary: "Collide",
				Query:   tt.query,
				Request: tt.request,
			}})
			if err == nil {
				t.Fatal("BuildCatalog: got nil error, want a property collision")
			}
			if !strings.Contains(err.Error(), `property "id"`) {
				t.Fatalf("error: got %v, want a property collision", err)
			}
		})
	}
}

func TestOpenMapBodyWithPathParamUsesBodyProperty(t *testing.T) {
	catalog, err := mcpserver.BuildCatalog([]openapi.Operation{{
		Method:  "patch",
		Path:    "/api/v1/state/:id",
		Auth:    openapi.AuthAPI,
		Summary: "Merge state",
		Request: map[string]any{},
	}})
	if err != nil {
		t.Fatalf("BuildCatalog: %v", err)
	}
	tool, ok := catalog.Lookup("patch_state_id")
	if !ok {
		t.Fatal("missing tool patch_state_id")
	}
	if !tool.BodyIsOpenMap {
		t.Error("BodyIsOpenMap: got false, want true")
	}
	if !reflect.DeepEqual(tool.BodyFields, []string{"body"}) {
		t.Errorf("body fields: got %v, want [body]", tool.BodyFields)
	}

	schema := decodeSchema(t, tool.InputSchema)
	props := objectAt(t, schema, "properties")
	body := objectAt(t, props, "body")
	if body["type"] != "object" || body["additionalProperties"] != true {
		t.Errorf("body schema: got %v, want an open object", body)
	}
	assertRequired(t, schema, "id")
}

func TestBuildCatalogRejectsDuplicateToolNames(t *testing.T) {
	op := openapi.Operation{
		Method:  "get",
		Path:    "/api/v1/things",
		Auth:    openapi.AuthAPI,
		Summary: "List things",
	}
	_, err := mcpserver.BuildCatalog([]openapi.Operation{op, op})
	if err == nil {
		t.Fatal("BuildCatalog: got nil error, want a duplicate name error")
	}
	if !strings.Contains(err.Error(), "duplicate tool name") {
		t.Fatalf("error: got %v, want a duplicate name error", err)
	}
}

func decodeSchema(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("decode input schema: %v", err)
	}
	return schema
}

func objectAt(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("missing %q in %v", key, m)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%q is not an object: %v", key, v)
	}
	return obj
}

func requiredNames(t *testing.T, schema map[string]any) []string {
	t.Helper()
	v, ok := schema["required"]
	if !ok {
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		t.Fatalf("required is not an array: %v", v)
	}
	names := make([]string, 0, len(list))
	for _, item := range list {
		name, ok := item.(string)
		if !ok {
			t.Fatalf("required item is not a string: %v", item)
		}
		names = append(names, name)
	}
	return names
}

func assertRequired(t *testing.T, schema map[string]any, name string) {
	t.Helper()
	if !slices.Contains(requiredNames(t, schema), name) {
		t.Errorf("required: got %v, want %q", requiredNames(t, schema), name)
	}
}

func isNullable(schema map[string]any) bool {
	switch typ := schema["type"].(type) {
	case string:
		return typ == "null"
	case []any:
		return slices.Contains(typ, "null")
	}
	if anyOf, ok := schema["anyOf"].([]any); ok {
		for _, variant := range anyOf {
			if obj, ok := variant.(map[string]any); ok && isNullable(obj) {
				return true
			}
		}
	}
	return false
}
