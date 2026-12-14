package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/handlers"
	"github.com/lebe-dev/turboist/internal/repo"
)

func TestAPITokensHandler_CreateReturnsTokenOnce(t *testing.T) {
	env := setupAPIEnv(t)
	wantScopes := []string{"tasks:read", "tasks:write", "projects:read"}
	resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "n8n",
		"scopes": wantScopes,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status: got %d, want %d", resp.StatusCode, http.StatusCreated)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	tok, _ := body["token"].(string)
	if tok == "" {
		t.Fatalf("token must be present in create response")
	}
	if _, ok := body["tokenHash"]; ok {
		t.Errorf("tokenHash must NOT leak in response")
	}
	if name, _ := body["name"].(string); name != "n8n" {
		t.Errorf("name: got %q, want %q", name, "n8n")
	}
	if gotScopes := scopesFromJSON(body["scopes"]); !reflect.DeepEqual(gotScopes, wantScopes) {
		t.Errorf("scopes: got %v, want %v", gotScopes, wantScopes)
	}

	// list must not include the plaintext token and must include scopes
	listResp, err := env.app.Test(env.authedReq(t, http.MethodGet, "/api/v1/api-tokens/", nil))
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list length: got %d, want 1", len(list))
	}
	if _, ok := list[0]["token"]; ok {
		t.Errorf("list must not expose token")
	}
	if _, ok := list[0]["tokenHash"]; ok {
		t.Errorf("list must not expose tokenHash")
	}
	if gotScopes := scopesFromJSON(list[0]["scopes"]); !reflect.DeepEqual(gotScopes, wantScopes) {
		t.Errorf("list scopes: got %v, want %v", gotScopes, wantScopes)
	}
}

func TestAPITokensHandler_CreateWithWildcard(t *testing.T) {
	env := setupAPIEnv(t)
	resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "full",
		"scopes": []string{"*"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status: got %d, want %d", resp.StatusCode, http.StatusCreated)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if got := scopesFromJSON(body["scopes"]); !reflect.DeepEqual(got, []string{"*"}) {
		t.Errorf("scopes: got %v, want [*]", got)
	}
}

func TestAPITokensHandler_CreateValidation(t *testing.T) {
	env := setupAPIEnv(t)

	resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{"name": "", "scopes": []string{"*"}}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("empty name: got %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}

	resp2, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{"name": strings.Repeat("a", 65), "scopes": []string{"*"}}))
	if err != nil {
		t.Fatal(err)
	}
	if resp2.StatusCode != http.StatusBadRequest {
		t.Errorf("long name: got %d, want %d", resp2.StatusCode, http.StatusBadRequest)
	}
}

func TestAPITokensHandler_CreateScopesValidation(t *testing.T) {
	env := setupAPIEnv(t)

	cases := []struct {
		name    string
		payload map[string]any
	}{
		{"missing scopes", map[string]any{"name": "n"}},
		{"empty scopes", map[string]any{"name": "n", "scopes": []string{}}},
		{"invalid scope", map[string]any{"name": "n", "scopes": []string{"foo:bar"}}},
		{"write without read", map[string]any{"name": "n", "scopes": []string{"tasks:write"}}},
		{"duplicate scope", map[string]any{"name": "n", "scopes": []string{"tasks:read", "tasks:read"}}},
		{"wildcard with other", map[string]any{"name": "n", "scopes": []string{"*", "tasks:read"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("status: got %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestAPITokensHandler_Delete(t *testing.T) {
	env := setupAPIEnv(t)

	resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "n8n",
		"scopes": []string{"*"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	id, _ := body["id"].(float64)
	if id == 0 {
		t.Fatalf("missing id in create response")
	}

	delResp, err := env.app.Test(env.authedReq(t, http.MethodDelete, "/api/v1/api-tokens/"+itoa(int64(id)), nil))
	if err != nil {
		t.Fatal(err)
	}
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status: got %d, want %d", delResp.StatusCode, http.StatusNoContent)
	}

	// second delete -> 404
	delResp2, err := env.app.Test(env.authedReq(t, http.MethodDelete, "/api/v1/api-tokens/"+itoa(int64(id)), nil))
	if err != nil {
		t.Fatal(err)
	}
	if delResp2.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete status: got %d, want %d", delResp2.StatusCode, http.StatusNotFound)
	}
}

func TestAPITokensHandler_APITokenForbiddenOnTokenRoutes(t *testing.T) {
	env := setupAPIEnv(t)

	// create a token via JWT
	resp, err := env.app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "n8n",
		"scopes": []string{"*"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	plain, _ := body["token"].(string)
	if plain == "" {
		t.Fatal("missing token")
	}

	// list using the API token -> must be rejected
	req := httptest.NewRequest(http.MethodGet, "/api/v1/api-tokens/", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	r, err := env.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("api-token access to /api-tokens: got %d, want %d", r.StatusCode, http.StatusUnauthorized)
	}
}

func TestAPITokensHandler_APITokenAccessesOtherRoutes(t *testing.T) {
	env := setupAPIEnv(t)

	// store a token directly via repo with a known plaintext
	plain, err := auth.GenerateAPIToken()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	hash := auth.HashAPIToken(plain, env.apiTokenSalt)
	if _, err := env.apiTokens.Create(context.Background(), 1, "n8n", hash, []string{"*"}); err != nil {
		t.Fatalf("repo create: %v", err)
	}

	// request /api/v1/settings with the api token -> 200
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	r, err := env.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusOK {
		t.Fatalf("api-token access to /settings: got %d, want 200", r.StatusCode)
	}
}

func TestAPITokensHandler_InvalidTokenRejected(t *testing.T) {
	env := setupAPIEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer garbage-not-a-token")
	r, err := env.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("garbage token: got %d, want 401", r.StatusCode)
	}
}

// scopesFromJSON extracts a []string from a JSON-decoded "scopes" field which
// arrives as []any (encoding/json default for arrays).
func scopesFromJSON(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func int64sFromJSON(v any) []int64 {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int64, 0, len(arr))
	for _, x := range arr {
		n, _ := x.(float64)
		out = append(out, int64(n))
	}
	return out
}

func setupAPITokensAppWithProjects(t *testing.T, env *apiEnv) *fiber.App {
	t.Helper()
	deps := httpapi.Deps{
		JWTIssuer:    env.jwt,
		APITokenRepo: env.apiTokens,
		APITokenSalt: env.apiTokenSalt,
	}
	app := httpapi.NewApp(deps)
	api := httpapi.RegisterRoutes(app, deps)
	handlers.NewAPITokensHandler(env.apiTokens, env.apiTokenSalt).
		WithProjectRepo(env.projects).
		Register(api.Group("/api-tokens", httpapi.RequireJWTAuth()))
	return app
}

func TestAPITokensHandler_ProjectScopeDefaultAll(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	resp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "default-all",
		"scopes": []string{"tasks:read"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status: got %d, want %d", resp.StatusCode, http.StatusCreated)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if got, _ := body["projectScopeMode"].(string); got != "all" {
		t.Errorf("projectScopeMode: got %q, want %q", got, "all")
	}
	if pt, exists := body["projectType"]; !exists || pt != nil {
		t.Errorf("projectType: got %v (exists=%v), want nil", pt, exists)
	}
	if got := int64sFromJSON(body["projectIds"]); got == nil || len(got) != 0 {
		t.Errorf("projectIds: got %#v, want empty non-nil []int64", got)
	}

	listResp, err := app.Test(env.authedReq(t, http.MethodGet, "/api/v1/api-tokens/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list status: got %d, want %d", listResp.StatusCode, http.StatusOK)
	}
	var list []map[string]any
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len: got %d, want 1", len(list))
	}
	if got, _ := list[0]["projectScopeMode"].(string); got != "all" {
		t.Errorf("list projectScopeMode: got %q, want %q", got, "all")
	}
	if pt, exists := list[0]["projectType"]; !exists || pt != nil {
		t.Errorf("list projectType: got %v (exists=%v), want nil", pt, exists)
	}
	if got := int64sFromJSON(list[0]["projectIds"]); got == nil || len(got) != 0 {
		t.Errorf("list projectIds: got %#v, want empty non-nil []int64", got)
	}
}

func TestAPITokensHandler_ProjectScopeProjectType(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	for _, pt := range []string{"software", "generic"} {
		t.Run(pt, func(t *testing.T) {
			resp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
				"name":             "type-" + pt,
				"scopes":           []string{"tasks:read"},
				"projectScopeMode": "project_type",
				"projectType":      pt,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("status: got %d, want %d", resp.StatusCode, http.StatusCreated)
			}
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if got, _ := body["projectScopeMode"].(string); got != "project_type" {
				t.Errorf("projectScopeMode: got %q, want %q", got, "project_type")
			}
			if got, _ := body["projectType"].(string); got != pt {
				t.Errorf("projectType: got %q, want %q", got, pt)
			}
			if got := int64sFromJSON(body["projectIds"]); got == nil || len(got) != 0 {
				t.Errorf("projectIds: got %#v, want empty non-nil []int64", got)
			}
		})
	}

	listResp, err := app.Test(env.authedReq(t, http.MethodGet, "/api/v1/api-tokens/", nil))
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list len: got %d, want 2", len(list))
	}
	for _, item := range list {
		if got, _ := item["projectScopeMode"].(string); got != "project_type" {
			t.Errorf("list projectScopeMode: got %q, want %q", got, "project_type")
		}
		if got, _ := item["projectType"].(string); got != "software" && got != "generic" {
			t.Errorf("list projectType: got %q", got)
		}
		if got := int64sFromJSON(item["projectIds"]); got == nil || len(got) != 0 {
			t.Errorf("list projectIds: got %#v, want empty non-nil []int64", got)
		}
	}
}

func TestAPITokensHandler_ProjectScopeProjects(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	ctx := context.Background()
	c, err := env.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P1", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P2", Color: "red"})
	if err != nil {
		t.Fatal(err)
	}

	resp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":             "proj-scoped",
		"scopes":           []string{"tasks:read"},
		"projectScopeMode": "projects",
		"projectIds":       []int64{p2.ID, p1.ID, p2.ID},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status: got %d, want %d", resp.StatusCode, http.StatusCreated)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	wantIDs := []int64{p1.ID, p2.ID}
	if got, _ := body["projectScopeMode"].(string); got != "projects" {
		t.Errorf("projectScopeMode: got %q, want %q", got, "projects")
	}
	if pt, exists := body["projectType"]; !exists || pt != nil {
		t.Errorf("projectType: got %v (exists=%v), want nil", pt, exists)
	}
	if got := int64sFromJSON(body["projectIds"]); !reflect.DeepEqual(got, wantIDs) {
		t.Errorf("projectIds: got %v, want %v", got, wantIDs)
	}

	listResp, err := app.Test(env.authedReq(t, http.MethodGet, "/api/v1/api-tokens/", nil))
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len: got %d, want 1", len(list))
	}
	if got, _ := list[0]["projectScopeMode"].(string); got != "projects" {
		t.Errorf("list projectScopeMode: got %q, want %q", got, "projects")
	}
	if pt, exists := list[0]["projectType"]; !exists || pt != nil {
		t.Errorf("list projectType: got %v (exists=%v), want nil", pt, exists)
	}
	if got := int64sFromJSON(list[0]["projectIds"]); !reflect.DeepEqual(got, wantIDs) {
		t.Errorf("list projectIds: got %v, want %v", got, wantIDs)
	}
}

func TestAPITokensHandler_ProjectScopeValidation(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	ctx := context.Background()
	c, err := env.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P1", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		payload map[string]any
	}{
		{"unknown mode", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "unknown",
		}},
		{"project_type missing projectType", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "project_type",
		}},
		{"project_type invalid projectType", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "project_type", "projectType": "invalid",
		}},
		{"projects empty projectIds", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "projects", "projectIds": []int64{},
		}},
		{"projects zero projectId", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "projects", "projectIds": []int64{0},
		}},
		{"projects negative projectId", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "projects", "projectIds": []int64{-5},
		}},
		{"projects non-existent projectId", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "projects", "projectIds": []int64{999999},
		}},
		{"all with projectType", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "all", "projectType": "software",
		}},
		{"all with projectIds", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "all", "projectIds": []int64{p1.ID},
		}},
		{"project_type with projectIds", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "project_type", "projectType": "software", "projectIds": []int64{p1.ID},
		}},
		{"projects with projectType", map[string]any{
			"name": "n", "scopes": []string{"*"}, "projectScopeMode": "projects", "projectType": "generic", "projectIds": []int64{p1.ID},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("status: got %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestAPITokensHandler_UpdatePermissions(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	ctx := context.Background()
	c, err := env.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P1", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P2", Color: "red"})
	if err != nil {
		t.Fatal(err)
	}

	createResp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "editable",
		"scopes": []string{"tasks:read"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create status: got %d, want 201", createResp.StatusCode)
	}
	var created map[string]any
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	id := int64(created["id"].(float64))
	plain, _ := created["token"].(string)

	// 1. Update only scopes: preserves projectScopeMode="all".
	patchURL := "/api/v1/api-tokens/" + itoa(id)
	resp, err := app.Test(env.authedReq(t, http.MethodPatch, patchURL, map[string]any{
		"scopes": []string{"tasks:read", "tasks:write"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch scopes status: got %d, want 200", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if got := scopesFromJSON(body["scopes"]); !reflect.DeepEqual(got, []string{"tasks:read", "tasks:write"}) {
		t.Errorf("scopes: got %v, want [tasks:read tasks:write]", got)
	}
	if got, _ := body["projectScopeMode"].(string); got != "all" {
		t.Errorf("projectScopeMode: got %q, want all", got)
	}
	if got, _ := body["name"].(string); got != "editable" {
		t.Errorf("name: got %q, want editable", got)
	}
	if _, ok := body["token"]; ok {
		t.Errorf("patch must not return plaintext token")
	}

	// 2. Update only projectScope to project_type: preserves scopes.
	resp, err = app.Test(env.authedReq(t, http.MethodPatch, patchURL, map[string]any{
		"projectScopeMode": "project_type",
		"projectType":      "software",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch project_type status: got %d, want 200", resp.StatusCode)
	}
	body = map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if got := scopesFromJSON(body["scopes"]); !reflect.DeepEqual(got, []string{"tasks:read", "tasks:write"}) {
		t.Errorf("scopes preserved: got %v", got)
	}
	if got, _ := body["projectScopeMode"].(string); got != "project_type" {
		t.Errorf("projectScopeMode: got %q, want project_type", got)
	}
	if got, _ := body["projectType"].(string); got != "software" {
		t.Errorf("projectType: got %q, want software", got)
	}

	// 3. Update both scopes and projectScope to explicit projects.
	resp, err = app.Test(env.authedReq(t, http.MethodPatch, patchURL, map[string]any{
		"scopes":           []string{"*"},
		"projectScopeMode": "projects",
		"projectIds":       []int64{p2.ID, p1.ID, p2.ID},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch projects status: got %d, want 200", resp.StatusCode)
	}
	body = map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if got := scopesFromJSON(body["scopes"]); !reflect.DeepEqual(got, []string{"*"}) {
		t.Errorf("scopes: got %v, want [*]", got)
	}
	if got, _ := body["projectScopeMode"].(string); got != "projects" {
		t.Errorf("projectScopeMode: got %q, want projects", got)
	}
	if pt, exists := body["projectType"]; !exists || pt != nil {
		t.Errorf("projectType: got %v (exists=%v), want nil", pt, exists)
	}
	if got := int64sFromJSON(body["projectIds"]); !reflect.DeepEqual(got, []int64{p1.ID, p2.ID}) {
		t.Errorf("projectIds: got %v, want [%d %d]", got, p1.ID, p2.ID)
	}

	// Verify the original plaintext token still authenticates against /settings.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	settingsResp, err := env.app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if settingsResp.StatusCode != http.StatusOK {
		t.Fatalf("settings with updated token: got %d, want 200", settingsResp.StatusCode)
	}
}

func TestAPITokensHandler_UpdateValidationAndAuth(t *testing.T) {
	env := setupAPIEnv(t)
	app := setupAPITokensAppWithProjects(t, env)

	ctx := context.Background()
	c, err := env.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := env.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "P1", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}

	createResp, err := app.Test(env.authedReq(t, http.MethodPost, "/api/v1/api-tokens/", map[string]any{
		"name":   "tok",
		"scopes": []string{"tasks:read"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var created map[string]any
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	id := int64(created["id"].(float64))
	plain, _ := created["token"].(string)
	patchURL := "/api/v1/api-tokens/" + itoa(id)

	cases422 := []struct {
		name    string
		payload map[string]any
	}{
		{"empty payload", map[string]any{}},
		{"projectType without mode", map[string]any{"projectType": "software"}},
		{"projectIds without mode", map[string]any{"projectIds": []int64{p1.ID}}},
		{"empty projectScopeMode", map[string]any{"projectScopeMode": ""}},
		{"empty scopes", map[string]any{"scopes": []string{}}},
		{"write without read", map[string]any{"scopes": []string{"tasks:write"}}},
		{"wildcard with other", map[string]any{"scopes": []string{"*", "tasks:read"}}},
		{"project_type missing projectType", map[string]any{"projectScopeMode": "project_type"}},
		{"projects empty projectIds", map[string]any{"projectScopeMode": "projects", "projectIds": []int64{}}},
		{"projects unknown projectId", map[string]any{"projectScopeMode": "projects", "projectIds": []int64{999999}}},
		{"all with projectType", map[string]any{"projectScopeMode": "all", "projectType": "software"}},
	}
	for _, tc := range cases422 {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := app.Test(env.authedReq(t, http.MethodPatch, patchURL, tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("status: got %d, want 422", resp.StatusCode)
			}
		})
	}

	// Invalid ID -> 400.
	badIDResp, err := app.Test(env.authedReq(t, http.MethodPatch, "/api/v1/api-tokens/abc", map[string]any{"scopes": []string{"*"}}))
	if err != nil {
		t.Fatal(err)
	}
	if badIDResp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid id: got %d, want 400", badIDResp.StatusCode)
	}

	// Missing token -> 404.
	notFoundResp, err := app.Test(env.authedReq(t, http.MethodPatch, "/api/v1/api-tokens/999999", map[string]any{"scopes": []string{"*"}}))
	if err != nil {
		t.Fatal(err)
	}
	if notFoundResp.StatusCode != http.StatusNotFound {
		t.Errorf("missing token: got %d, want 404", notFoundResp.StatusCode)
	}

	// Other user's token -> 404.
	otherUserJWT, _, err := env.jwt.Issue(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	otherReq := httptest.NewRequest(http.MethodPatch, patchURL, strings.NewReader(`{"scopes":["tasks:read"]}`))
	otherReq.Header.Set("Content-Type", "application/json")
	otherReq.Header.Set("Authorization", "Bearer "+otherUserJWT)
	otherResp, err := app.Test(otherReq)
	if err != nil {
		t.Fatal(err)
	}
	if otherResp.StatusCode != http.StatusNotFound {
		t.Errorf("other-user token: got %d, want 404", otherResp.StatusCode)
	}

	// API-token caller -> 401.
	apiReq := httptest.NewRequest(http.MethodPatch, patchURL, strings.NewReader(`{"scopes":["*"]}`))
	apiReq.Header.Set("Content-Type", "application/json")
	apiReq.Header.Set("Authorization", "Bearer "+plain)
	apiResp, err := app.Test(apiReq)
	if err != nil {
		t.Fatal(err)
	}
	if apiResp.StatusCode != http.StatusUnauthorized {
		t.Errorf("api-token caller: got %d, want 401", apiResp.StatusCode)
	}
}
