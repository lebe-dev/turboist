package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/mcpserver"
	"github.com/lebe-dev/turboist/internal/model"
)

func TestAuthInfo_FullAccessAndHasScope(t *testing.T) {
	sw := model.ProjectTypeSoftware

	cases := []struct {
		name           string
		info           mcpserver.AuthInfo
		wantFullAccess bool
		wantTasksRead  bool
		wantProjWrite  bool
	}{
		{
			name:           "jwt session",
			info:           mcpserver.AuthInfo{Method: mcpserver.AuthMethodJWT},
			wantFullAccess: true,
			wantTasksRead:  true,
			wantProjWrite:  true,
		},
		{
			name: "wildcard api token with all project scope",
			info: mcpserver.AuthInfo{
				Method:       mcpserver.AuthMethodAPIToken,
				Scopes:       []string{auth.ScopeWildcard},
				ProjectScope: model.ProjectScope{Mode: model.ProjectScopeAll},
			},
			wantFullAccess: true,
			wantTasksRead:  true,
			wantProjWrite:  true,
		},
		{
			name: "wildcard api token with project_type restriction",
			info: mcpserver.AuthInfo{
				Method:       mcpserver.AuthMethodAPIToken,
				Scopes:       []string{auth.ScopeWildcard},
				ProjectScope: model.ProjectScope{Mode: model.ProjectScopeProjectType, ProjectType: &sw},
			},
			wantFullAccess: false,
			wantTasksRead:  true,
			wantProjWrite:  true,
		},
		{
			name: "wildcard api token with projects restriction",
			info: mcpserver.AuthInfo{
				Method:       mcpserver.AuthMethodAPIToken,
				Scopes:       []string{auth.ScopeWildcard},
				ProjectScope: model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{3, 12}},
			},
			wantFullAccess: false,
			wantTasksRead:  true,
			wantProjWrite:  true,
		},
		{
			name: "restricted scopes api token",
			info: mcpserver.AuthInfo{
				Method:       mcpserver.AuthMethodAPIToken,
				Scopes:       []string{"tasks:read"},
				ProjectScope: model.ProjectScope{Mode: model.ProjectScopeAll},
			},
			wantFullAccess: false,
			wantTasksRead:  true,
			wantProjWrite:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.info.FullAccess(); got != tc.wantFullAccess {
				t.Errorf("FullAccess() = %v, want %v", got, tc.wantFullAccess)
			}
			if got := tc.info.HasScope("tasks:read"); got != tc.wantTasksRead {
				t.Errorf("HasScope(tasks:read) = %v, want %v", got, tc.wantTasksRead)
			}
			if got := tc.info.HasScope("projects:write"); got != tc.wantProjWrite {
				t.Errorf("HasScope(projects:write) = %v, want %v", got, tc.wantProjWrite)
			}
		})
	}
}

func TestGetTokenPermissions_ProjectScope(t *testing.T) {
	cat := buildCatalog(t)
	h := mcpserver.NewHandler(cat, nil)

	callPermissions := func(t *testing.T, info mcpserver.AuthInfo) (string, map[string]any) {
		t.Helper()
		httpHandler := h.HTTPHandler(func(*http.Request) (mcpserver.AuthInfo, bool) {
			return info, true
		})
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_token_permissions"}}`
		req := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		httpHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}
		var rpc struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &rpc); err != nil {
			t.Fatalf("unmarshal rpc: %v", err)
		}
		if rpc.Result.IsError || len(rpc.Result.Content) == 0 {
			t.Fatalf("unexpected tool result: %+v", rpc.Result)
		}
		raw := rpc.Result.Content[0].Text
		var parsed map[string]any
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			t.Fatalf("unmarshal permissions: %v", err)
		}
		return raw, parsed
	}

	sw := model.ProjectTypeSoftware

	t.Run("project_type wildcard token", func(t *testing.T) {
		raw, got := callPermissions(t, mcpserver.AuthInfo{
			Method:       mcpserver.AuthMethodAPIToken,
			TokenName:    "SW",
			Scopes:       []string{auth.ScopeWildcard},
			ProjectScope: model.ProjectScope{Mode: model.ProjectScopeProjectType, ProjectType: &sw},
		})
		if got["fullAccess"] != false {
			t.Errorf("fullAccess = %v, want false", got["fullAccess"])
		}
		if got["projectScopeMode"] != "project_type" {
			t.Errorf("projectScopeMode = %v, want project_type", got["projectScopeMode"])
		}
		if got["projectType"] != "software" {
			t.Errorf("projectType = %v, want software", got["projectType"])
		}
		if !strings.Contains(raw, `"projectIds":[]`) {
			t.Errorf("raw = %s, want non-null empty projectIds", raw)
		}
		effRaw, _ := json.Marshal(got["effectiveScopes"])
		var eff []string
		_ = json.Unmarshal(effRaw, &eff)
		if !slices.Equal(eff, auth.ValidScopes) {
			t.Errorf("effectiveScopes = %v, want %v", eff, auth.ValidScopes)
		}
		if int(got["availableToolsCount"].(float64)) != cat.Len()+1 {
			t.Errorf("availableToolsCount = %v, want %d", got["availableToolsCount"], cat.Len()+1)
		}
	})

	t.Run("projects restricted token sorts ids", func(t *testing.T) {
		raw, got := callPermissions(t, mcpserver.AuthInfo{
			Method:       mcpserver.AuthMethodAPIToken,
			TokenName:    "Projects",
			Scopes:       []string{"tasks:read"},
			ProjectScope: model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{12, 3}},
		})
		if got["fullAccess"] != false {
			t.Errorf("fullAccess = %v, want false", got["fullAccess"])
		}
		if got["projectScopeMode"] != "projects" {
			t.Errorf("projectScopeMode = %v, want projects", got["projectScopeMode"])
		}
		if !strings.Contains(raw, `"projectType":null`) {
			t.Errorf("raw = %s, want projectType:null", raw)
		}
		if !strings.Contains(raw, `"projectIds":[3,12]`) {
			t.Errorf("raw = %s, want sorted projectIds:[3,12]", raw)
		}
	})

	t.Run("jwt session ignores non-all project scope", func(t *testing.T) {
		raw, got := callPermissions(t, mcpserver.AuthInfo{
			Method:       mcpserver.AuthMethodJWT,
			ProjectScope: model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{1}},
		})
		if got["fullAccess"] != true {
			t.Errorf("fullAccess = %v, want true", got["fullAccess"])
		}
		if got["projectScopeMode"] != "all" {
			t.Errorf("projectScopeMode = %v, want all", got["projectScopeMode"])
		}
		if !strings.Contains(raw, `"projectType":null`) {
			t.Errorf("raw = %s, want projectType:null", raw)
		}
		if !strings.Contains(raw, `"projectIds":[]`) {
			t.Errorf("raw = %s, want projectIds:[]", raw)
		}
	})

	_ = context.Background()
}
