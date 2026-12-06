package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/swaggest/jsonschema-go"

	"github.com/lebe-dev/turboist/internal/httpapi/openapi"
)

// inputBinding records where each argument goes when the tool dispatches the
// HTTP request.
type inputBinding struct {
	schema      json.RawMessage
	queryParams []string
	bodyFields  []string
	openMap     bool
}

func buildInput(r *jsonschema.Reflector, op openapi.Operation, pathParams []string) (inputBinding, error) {
	var binding inputBinding

	root := jsonschema.Schema{}
	root.AddType(jsonschema.Object)

	props := make(map[string]jsonschema.SchemaOrBool)
	sources := make(map[string]string)
	var required []string

	add := func(name, source string, schema jsonschema.SchemaOrBool) error {
		if prev, ok := sources[name]; ok {
			return fmt.Errorf("property %q is both %s and %s", name, prev, source)
		}
		sources[name] = source
		props[name] = schema
		return nil
	}

	stringParams := make(map[string]bool, len(op.StringParams))
	for _, name := range op.StringParams {
		stringParams[name] = true
	}
	for _, name := range pathParams {
		prop := jsonschema.Schema{}
		if stringParams[name] {
			prop.AddType(jsonschema.String)
		} else {
			prop.AddType(jsonschema.Integer)
		}
		if err := add(name, "a path parameter", prop.ToSchemaOrBool()); err != nil {
			return inputBinding{}, err
		}
		required = append(required, name)
	}

	var definitions map[string]jsonschema.SchemaOrBool

	if op.Query != nil {
		query, err := r.Reflect(op.Query, jsonschema.PropertyNameTag("query"))
		if err != nil {
			return inputBinding{}, fmt.Errorf("query: %w", err)
		}
		names := sortedPropertyNames(query.Properties)
		for _, name := range names {
			if err := add(name, "a query parameter", query.Properties[name]); err != nil {
				return inputBinding{}, err
			}
		}
		required = append(required, query.Required...)
		if err := mergeDefinitions(&definitions, query.Definitions); err != nil {
			return inputBinding{}, err
		}
		binding.queryParams = names
	}

	if op.Request != nil {
		if isMapType(op.Request) {
			binding.openMap = true
			if len(pathParams) == 0 && len(binding.queryParams) == 0 {
				allowed := true
				root.AdditionalProperties = &jsonschema.SchemaOrBool{TypeBoolean: &allowed}
			} else {
				open := openObject()
				if err := add("body", "an open-map body", open.ToSchemaOrBool()); err != nil {
					return inputBinding{}, err
				}
				binding.bodyFields = []string{"body"}
			}
		} else {
			body, err := r.Reflect(op.Request)
			if err != nil {
				return inputBinding{}, fmt.Errorf("body: %w", err)
			}
			names := sortedPropertyNames(body.Properties)
			for _, name := range names {
				if err := add(name, "a body field", body.Properties[name]); err != nil {
					return inputBinding{}, err
				}
			}
			if err := mergeDefinitions(&definitions, body.Definitions); err != nil {
				return inputBinding{}, err
			}
			binding.bodyFields = names
		}
	}

	if len(props) > 0 {
		root.Properties = props
	}
	root.Required = required
	root.Definitions = definitions

	raw, err := json.Marshal(root)
	if err != nil {
		return inputBinding{}, fmt.Errorf("marshal schema: %w", err)
	}
	binding.schema = raw

	return binding, nil
}

// openObject is a free-form JSON object, the schema of an open-map body.
func openObject() jsonschema.Schema {
	schema := jsonschema.Schema{}
	schema.AddType(jsonschema.Object)
	allowed := true
	schema.AdditionalProperties = &jsonschema.SchemaOrBool{TypeBoolean: &allowed}
	return schema
}

func sortedPropertyNames(props map[string]jsonschema.SchemaOrBool) []string {
	if len(props) == 0 {
		return nil
	}
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// mergeDefinitions copies reflected definitions into one root document. The
// same Go type reflects to the same definition, so an equal name is expected;
// a differing schema under one name would make references ambiguous.
func mergeDefinitions(dst *map[string]jsonschema.SchemaOrBool, src map[string]jsonschema.SchemaOrBool) error {
	if len(src) == 0 {
		return nil
	}
	if *dst == nil {
		*dst = make(map[string]jsonschema.SchemaOrBool, len(src))
	}
	for name, schema := range src {
		if prev, ok := (*dst)[name]; ok {
			same, err := sameSchema(prev, schema)
			if err != nil {
				return err
			}
			if !same {
				return fmt.Errorf("definition %q collides", name)
			}
			continue
		}
		(*dst)[name] = schema
	}
	return nil
}

func sameSchema(a, b jsonschema.SchemaOrBool) (bool, error) {
	left, err := json.Marshal(a)
	if err != nil {
		return false, err
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(left, right), nil
}

func isMapType(v any) bool {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Map
}

func newReflector(ops []openapi.Operation) *jsonschema.Reflector {
	r := &jsonschema.Reflector{}
	r.AddTypeMapping(json.RawMessage{}, new(any))
	r.DefaultOptions = append(r.DefaultOptions,
		jsonschema.InterceptDefName(genericDefName),
		jsonschema.InterceptNullability(markOptionalNullable),
	)
	mapOptionalTypes(r, ops)
	return r
}

// genericDefName shortens a generic instantiation: the reflector spells out
// every type argument's import path, so `dto.PagedResponse[dto.TaskDTO]`
// becomes `DtoPagedResponseTaskDTO`.
func genericDefName(t reflect.Type, name string) string {
	base, args, ok := strings.Cut(t.Name(), "[")
	if !ok {
		return name
	}
	var b strings.Builder
	if pkg := t.PkgPath(); pkg != "" {
		pkg = pkg[strings.LastIndex(pkg, "/")+1:]
		b.WriteString(strings.ToUpper(pkg[:1]))
		b.WriteString(pkg[1:])
	}
	b.WriteString(base)
	for arg := range strings.SplitSeq(strings.TrimSuffix(args, "]"), ",") {
		arg = strings.TrimSpace(arg)
		arg = arg[strings.LastIndexAny(arg, "./")+1:]
		b.WriteString(strings.ToUpper(arg[:1]))
		b.WriteString(arg[1:])
	}
	return b.String()
}

// optionalMarker is satisfied by dto.Optional[T]: a PATCH field that tells an
// absent key from an explicit null. On the wire it is just a nullable T.
type optionalMarker interface {
	IsAbsent() bool
	IsNull() bool
	IsSet() bool
}

var optionalMarkerType = reflect.TypeOf((*optionalMarker)(nil)).Elem()

// markOptionalNullable adds null to an Optional[T] property: the reflector
// decides nullability from the Go field type, which is a struct, not a pointer.
func markOptionalNullable(p jsonschema.InterceptNullabilityParams) {
	if p.NullAdded || !p.Type.Implements(optionalMarkerType) {
		return
	}
	if p.Schema.Ref != nil {
		ref := *p.Schema
		*p.Schema = jsonschema.Schema{AnyOf: []jsonschema.SchemaOrBool{
			jsonschema.Null.ToSchemaOrBool(),
			ref.ToSchemaOrBool(),
		}}
		return
	}
	p.Schema.AddType(jsonschema.Null)
}

// mapOptionalTypes finds every Optional[T] reachable from the operations and
// maps it to *T, which the reflector renders as a nullable T.
func mapOptionalTypes(r *jsonschema.Reflector, ops []openapi.Operation) {
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		if t.Implements(optionalMarkerType) {
			if m, ok := t.MethodByName("Value"); ok && m.Type.NumOut() == 2 {
				inner := m.Type.Out(0)
				r.AddTypeMapping(reflect.New(t).Elem().Interface(), reflect.New(inner).Interface())
				walk(inner)
			}
			return
		}
		for i := 0; i < t.NumField(); i++ {
			walk(t.Field(i).Type)
		}
	}
	for _, op := range ops {
		for _, v := range []any{op.Query, op.Request} {
			if v != nil {
				walk(reflect.TypeOf(v))
			}
		}
	}
}
