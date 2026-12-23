package pocketbase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/henriquemanduca/mia/internal/domain"
)

func makeTestJWT(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	return header + "." + payload + ".sig"
}

func TestNormalizeTimestamp(t *testing.T) {
	got := NormalizeTimestamp("2026-12-20 16:20:00.123Z")
	want := "2026-12-20T16:20:00Z"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := NormalizeTimestamp("2026-12-20T16:20:00Z"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCanonicalCollectionsMatchSchemaFile(t *testing.T) {
	schemaPath := filepath.Join("..", "..", "schema", "pb_schema.json")
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read pb_schema.json: %v", err)
	}
	var fromFile []pbCollection
	if err := json.Unmarshal(raw, &fromFile); err != nil {
		t.Fatalf("unmarshal pb_schema.json: %v", err)
	}
	canonical := CanonicalCollections("pbc_miaprojects")
	if !reflect.DeepEqual(canonical, fromFile) {
		t.Fatalf("CanonicalCollections drifts from schema/pb_schema.json:\ngot:  %+v\nwant: %+v", canonical, fromFile)
	}
}

func TestAuthLifecycleRefreshAndReauth(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	soonExp := makeTestJWT(now.Add(2 * time.Hour))
	freshExp := makeTestJWT(now.Add(72 * time.Hour))
	expired := makeTestJWT(now.Add(-1 * time.Hour))

	refreshCalls := 0
	loginCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/users/auth-refresh":
			refreshCalls++
			if r.Header.Get("Authorization") != soonExp {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "bad token"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  freshExp,
				"record": map[string]any{"id": "usr_1", "email": "agent@example.com"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/users/auth-with-password":
			loginCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  freshExp,
				"record": map[string]any{"id": "usr_1", "email": "agent@example.com"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/collections/projects/records":
			if r.Header.Get("Authorization") != freshExp {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "unauthorized"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 50, "totalItems": 0, "totalPages": 0, "items": []any{},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Auto-refresh config token near expiry.
	var updatedToken string
	c, err := NewClient(srv.URL,
		WithToken(soonExp, "config"),
		WithClock(func() time.Time { return now }),
		WithTokenUpdater(func(s domain.AuthSession) error {
			updatedToken = s.Token
			return nil
		}),
	)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := c.EnsureAuth(context.Background()); err != nil {
		t.Fatalf("EnsureAuth refresh failed: %v", err)
	}
	if refreshCalls != 1 || updatedToken != freshExp {
		t.Fatalf("refreshCalls=%d updatedToken=%q", refreshCalls, updatedToken)
	}

	// 2. Expired token without env creds returns ExitAuth.
	cExp, _ := NewClient(srv.URL,
		WithToken(expired, "config"),
		WithClock(func() time.Time { return now }),
	)
	if err := cExp.EnsureAuth(context.Background()); domain.ExitCodeOf(err) != domain.ExitAuth {
		t.Fatalf("expected ExitAuth for expired token, got %v", err)
	}

	// 3. Expired token with env creds logs in headlessly.
	cEnv, _ := NewClient(srv.URL,
		WithToken(expired, "config"),
		WithClock(func() time.Time { return now }),
		WithEnvCredentials("agent@example.com", "pw"),
	)
	if err := cEnv.EnsureAuth(context.Background()); err != nil {
		t.Fatalf("expected headless reauth to succeed, got %v", err)
	}
	if loginCalls != 1 || cEnv.Token() != freshExp {
		t.Fatalf("loginCalls=%d token=%q", loginCalls, cEnv.Token())
	}

	// 4. 401 retry once using env credentials.
	cRetry, _ := NewClient(srv.URL,
		WithToken("stale-but-no-exp", "config"),
		WithEnvCredentials("agent@example.com", "pw"),
	)
	if _, err := cRetry.ListProjects(context.Background(), 1, 50, "slug"); err != nil {
		t.Fatalf("expected 401 retry to succeed, got %v", err)
	}
	if loginCalls != 2 {
		t.Fatalf("expected loginCalls=2 after 401 retry, got %d", loginCalls)
	}
}

func TestSetupIdempotentAndUserCreation(t *testing.T) {
	collections := map[string]pbCollection{
		"users": {ID: "_pb_users_auth_", Name: "users", Type: "auth"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/_superusers/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "su-tok", "record": map[string]any{"id": "su1"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/collections/"):
			if r.Header.Get("Authorization") != "su-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			name := strings.TrimPrefix(r.URL.Path, "/api/collections/")
			col, ok := collections[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
				return
			}
			_ = json.NewEncoder(w).Encode(col)
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections":
			var def pbCollection
			if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if def.ID == "" {
				def.ID = "gen_" + def.Name
			}
			collections[def.Name] = def
			_ = json.NewEncoder(w).Encode(def)
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/users/records":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "usr_new", "email": "agent@example.com"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL)
	rep1, err := c.Setup(context.Background(), SetupOptions{
		SuperuserEmail:    "admin@example.com",
		SuperuserPassword: "pw",
		CreateUser:        true,
		UserEmail:         "agent@example.com",
		UserPassword:      "secret1234",
		UserName:          "Agent",
	})
	if err != nil {
		t.Fatalf("first setup failed: %v", err)
	}
	if !rep1.UserCreated || rep1.Collections[1].Status != "created" || rep1.Collections[2].Status != "created" || rep1.Collections[3].Status != "created" {
		t.Fatalf("unexpected first report: %+v", rep1)
	}

	// Second setup is idempotent.
	rep2, err := c.Setup(context.Background(), SetupOptions{
		SuperuserEmail:    "admin@example.com",
		SuperuserPassword: "pw",
	})
	if err != nil {
		t.Fatalf("second setup failed: %v", err)
	}
	if rep2.Collections[1].Status != "exists" || rep2.Collections[2].Status != "exists" || rep2.Collections[3].Status != "exists" {
		t.Fatalf("unexpected second report: %+v", rep2)
	}
}

func TestSetupMigratesExistingCollections(t *testing.T) {
	// Simulate an existing PocketBase v0.23+ server with system id fields,
	// PocketBase-assigned field IDs, backtick-quoted indexes, a drifted rule on projects,
	// a custom field on memories, and NO attachments collection yet.
	collections := map[string]map[string]any{
		"users": {"id": "_pb_users_auth_", "name": "users", "type": "auth"},
		"projects": {
			"id":         "existing_proj_id",
			"name":       "projects",
			"type":       "base",
			"system":     false,
			"listRule":   "@request.auth.id != ''", // drifted rule
			"viewRule":   authRule,
			"createRule": authRule,
			"updateRule": authRule,
			"deleteRule": authRule,
			"fields": []any{
				map[string]any{"id": "text3208210256", "name": "id", "type": "text", "system": true, "primaryKey": true, "required": true},
				map[string]any{"id": "slug_fid", "name": "slug", "type": "text", "required": true, "min": float64(1), "max": float64(64), "pattern": `^[a-z0-9]+(?:-[a-z0-9]+)*$`},
				map[string]any{"id": "name_fid", "name": "name", "type": "text", "max": float64(120)},
				map[string]any{"id": "desc_fid", "name": "description", "type": "text", "max": float64(1000)},
				map[string]any{"id": "created_fid", "name": "created", "type": "autodate", "onCreate": true, "onUpdate": false},
				map[string]any{"id": "updated_fid", "name": "updated", "type": "autodate", "onCreate": true, "onUpdate": true},
			},
			"indexes": []any{
				"CREATE UNIQUE INDEX `idx_projects_slug` ON `projects` (`slug`)",
			},
		},
		"memories": {
			"id":         "existing_mem_id",
			"name":       "memories",
			"type":       "base",
			"system":     false,
			"listRule":   authRule,
			"viewRule":   authRule,
			"createRule": authRule,
			"updateRule": authRule,
			"deleteRule": authRule,
			"fields": []any{
				map[string]any{"id": "text3208210256", "name": "id", "type": "text", "system": true, "primaryKey": true, "required": true},
				map[string]any{"id": "proj_rel", "name": "project", "type": "relation", "required": false, "collectionId": "existing_proj_id", "maxSelect": float64(1), "cascadeDelete": false},
				map[string]any{"id": "title_fid", "name": "title", "type": "text", "required": true, "min": float64(1), "max": float64(255)},
				map[string]any{"id": "content_fid", "name": "content", "type": "text", "required": true, "max": float64(domain.MaxContentBytes)},
				map[string]any{"id": "tags_fid", "name": "tags", "type": "json", "maxSize": float64(65536)},
				map[string]any{"id": "custom_fid", "name": "custom_note", "type": "text", "max": float64(100)},
				map[string]any{"id": "created_fid", "name": "created", "type": "autodate", "onCreate": true, "onUpdate": false},
				map[string]any{"id": "updated_fid", "name": "updated", "type": "autodate", "onCreate": true, "onUpdate": true},
			},
			"indexes": []any{
				"CREATE INDEX `idx_memories_project_updated` ON `memories` (`project`, `updated`)",
				"CREATE INDEX `idx_memories_updated` ON `memories` (`updated`)",
			},
		},
	}

	patchCount := 0
	var patchedProjects map[string]any
	var createdAttachments pbCollection

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/_superusers/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "su-tok", "record": map[string]any{"id": "su1"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/collections/"):
			name := strings.TrimPrefix(r.URL.Path, "/api/collections/")
			col, ok := collections[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
				return
			}
			_ = json.NewEncoder(w).Encode(col)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/collections/"):
			patchCount++
			targetID := strings.TrimPrefix(r.URL.Path, "/api/collections/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for name, col := range collections {
				if col["id"] == targetID || name == targetID {
					collections[name] = body
					if name == "projects" {
						patchedProjects = body
					}
					_ = json.NewEncoder(w).Encode(body)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections":
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			if raw["name"] == "attachments" {
				b, _ := json.Marshal(raw)
				_ = json.Unmarshal(b, &createdAttachments)
			}
			collections[raw["name"].(string)] = raw
			_ = json.NewEncoder(w).Encode(raw)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL)
	rep1, err := c.Setup(context.Background(), SetupOptions{SuperuserEmail: "admin@example.com", SuperuserPassword: "pw"})
	if err != nil {
		t.Fatalf("migration setup failed: %v", err)
	}
	if rep1.Collections[1].Status != "updated" || rep1.Collections[2].Status != "exists" || rep1.Collections[3].Status != "created" {
		t.Fatalf("unexpected migration report: %+v", rep1.Collections)
	}
	if patchCount != 1 {
		t.Fatalf("expected 1 PATCH (projects only), got %d", patchCount)
	}
	// Verify system id field and field IDs were preserved on PATCH.
	hasSystemID := false
	hasSlugFID := false
	for _, f := range patchedProjects["fields"].([]any) {
		fm := f.(map[string]any)
		if fm["name"] == "id" && fm["system"] == true && fm["primaryKey"] == true {
			hasSystemID = true
		}
		if fm["name"] == "slug" && fm["id"] == "slug_fid" {
			hasSlugFID = true
		}
	}
	if !hasSystemID || !hasSlugFID {
		t.Fatalf("PATCH dropped system id or field id: %+v", patchedProjects["fields"])
	}
	// Verify attachments collection linked to actual existing_mem_id.
	linkedMemCol := ""
	for _, f := range createdAttachments.Fields {
		if f.Name == "memory" {
			linkedMemCol = f.CollectionID
		}
	}
	if linkedMemCol != "existing_mem_id" {
		t.Fatalf("attachments.memory collectionId = %q, want existing_mem_id", linkedMemCol)
	}

	// Re-running setup sends zero PATCH requests and reports "exists" for all 3.
	patchCount = 0
	rep2, err := c.Setup(context.Background(), SetupOptions{SuperuserEmail: "admin@example.com", SuperuserPassword: "pw"})
	if err != nil {
		t.Fatalf("second setup failed: %v", err)
	}
	if patchCount != 0 {
		t.Fatalf("expected 0 PATCHes on idempotent rerun, got %d", patchCount)
	}
	if rep2.Collections[1].Status != "exists" || rep2.Collections[2].Status != "exists" || rep2.Collections[3].Status != "exists" {
		t.Fatalf("expected all exists on rerun, got %+v", rep2.Collections)
	}
}

func TestProjectMemoryOperationsAndPagination(t *testing.T) {
	// Track query params for progressive disclosure verification.
	var lastMemFields string
	var lastMemFilter string

	memories := map[string]map[string]any{
		"m1": {"id": "m1", "project": "p1", "title": "First", "content": "Secret body 1", "tags": []string{"go"}, "created": "2026-12-20 10:00:00.000Z", "updated": "2026-12-20 12:00:00.000Z"},
		"m2": {"id": "m2", "project": "p1", "title": "Second", "content": "Secret body 2", "tags": []string{"cli"}, "created": "2026-12-20 10:00:00.000Z", "updated": "2026-12-20 11:00:00.000Z"},
		"m3": {"id": "m3", "project": "p1", "title": "Third", "content": "Secret body 3", "tags": []string{}, "created": "2026-12-20 10:00:00.000Z", "updated": "2026-12-20 10:00:00.000Z"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == projectsRecordsPath:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "Failed to create record.",
				"data": map[string]any{
					"slug": map[string]any{"code": "validation_not_unique", "message": "Value must be unique."},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == projectsRecordsPath:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 1, "totalItems": 1, "totalPages": 1,
				"items": []map[string]any{{"id": "p1", "slug": "mia", "name": "Mia", "created": "2026-12-20 10:00:00.000Z", "updated": "2026-12-20 10:00:00.000Z"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == memoriesRecordsPath:
			lastMemFields = r.URL.Query().Get("fields")
			lastMemFilter = r.URL.Query().Get("filter")
			var items []map[string]any
			for _, m := range memories {
				if strings.Contains(lastMemFilter, "project = 'p1'") && m["project"] != "p1" {
					continue
				}
				cp := map[string]any{
					"id": m["id"], "project": m["project"], "title": m["title"],
					"tags": m["tags"], "created": m["created"], "updated": m["updated"],
					"expand": map[string]any{"project": map[string]any{"slug": "mia", "name": "Mia"}},
				}
				if lastMemFields == "" {
					cp["content"] = m["content"]
				}
				items = append(items, cp)
			}
			sort.Slice(items, func(i, j int) bool {
				return items[i]["updated"].(string) > items[j]["updated"].(string)
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 100, "totalItems": len(items), "totalPages": 1, "items": items,
			})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, memoriesRecordsPath+"/"):
			id := strings.TrimPrefix(r.URL.Path, memoriesRecordsPath+"/")
			var patch map[string]any
			_ = json.NewDecoder(r.Body).Decode(&patch)
			m := memories[id]
			for k, v := range patch {
				m[k] = v
			}
			_ = json.NewEncoder(w).Encode(m)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, memoriesRecordsPath+"/"):
			id := strings.TrimPrefix(r.URL.Path, memoriesRecordsPath+"/")
			delete(memories, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithToken("tok", "env"))

	// Unique slug violation maps to ExitConflict.
	if _, err := c.CreateProject(context.Background(), "mia", "", ""); domain.ExitCodeOf(err) != domain.ExitConflict {
		t.Fatalf("expected ExitConflict, got %v", err)
	}

	// Metadata-only ListMemories omits content on wire.
	res, err := c.ListMemories(context.Background(), ListMemoriesOptions{
		Scope:          domain.Scope{Kind: domain.ScopeProject, ProjectSlug: "mia"},
		Tags:           []string{"go"},
		Query:          "secret",
		IncludeContent: false,
	})
	if err != nil {
		t.Fatalf("ListMemories metadata failed: %v", err)
	}
	if lastMemFields != memoryMetadataFields {
		t.Fatalf("expected fields=%q, got %q", memoryMetadataFields, lastMemFields)
	}
	if len(res.Items) != 3 || res.Items[0].Content != nil {
		t.Fatalf("expected nil Content in metadata mode, got %+v", res.Items[0])
	}
	if res.Items[0].ProjectSlug != "mia" || res.Items[0].Updated != "2026-12-20T12:00:00Z" {
		t.Fatalf("unexpected memory item: %+v", res.Items[0])
	}

	// OrphanProjectMemories detaches all 3 memories.
	orphaned, err := c.OrphanProjectMemories(context.Background(), "p1")
	if err != nil || orphaned != 3 {
		t.Fatalf("OrphanProjectMemories = %d, err = %v; want 3", orphaned, err)
	}
	for id, m := range memories {
		if m["project"] != "" {
			t.Fatalf("memory %s still linked to %v", id, m["project"])
		}
	}

	// Re-link two memories and test DeleteProjectMemories.
	memories["m1"]["project"] = "p1"
	memories["m2"]["project"] = "p1"
	deleted, err := c.DeleteProjectMemories(context.Background(), "p1")
	if err != nil || deleted != 2 {
		t.Fatalf("DeleteProjectMemories = %d, err = %v; want 2", deleted, err)
	}
	if len(memories) != 1 {
		t.Fatalf("expected 1 remaining orphaned memory, got %d", len(memories))
	}
}

func makeTestJWTWithClaims(claims map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	raw, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return header + "." + payload + ".sig"
}

func TestAuthWithPasswordErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["identity"] {
		case "bad@example.com":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  400,
				"message": "Failed to authenticate.",
				"data":    map[string]any{},
			})
		case "validation@example.com":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  400,
				"message": "An error occurred while validating the submitted data.",
				"data": map[string]any{
					"password": map[string]any{"code": "validation_required", "message": "Missing required value."},
				},
			})
		case "mfa@example.com":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mfaId": "mfa_123",
			})
		case "forbidden@example.com":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  403,
				"message": "The request doesn't satisfy the collection requirements to authenticate.",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL)

	// 1. User invalid credentials (HTTP 400 without field errors) -> ExitAuth with user hint.
	_, err := c.AuthWithPassword(context.Background(), "users", "bad@example.com", "wrong")
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitAuth {
		t.Fatalf("expected ExitAuth for user bad credentials, got %v", err)
	}
	if appErr.Hint != "check email and password" {
		t.Fatalf("unexpected user login hint: %q", appErr.Hint)
	}

	// 2. Superuser invalid credentials -> ExitAuth with superuser hint.
	_, err = c.AuthWithPassword(context.Background(), "_superusers", "bad@example.com", "wrong")
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitAuth {
		t.Fatalf("expected ExitAuth for superuser bad credentials, got %v", err)
	}
	if appErr.Hint != "check superuser email and password" {
		t.Fatalf("unexpected superuser login hint: %q", appErr.Hint)
	}

	// 3. HTTP 400 with field validation details -> ExitUsage.
	_, err = c.AuthWithPassword(context.Background(), "users", "validation@example.com", "pw")
	if domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for validation error, got %v", err)
	}

	// 4. HTTP 401 with mfaId -> ExitAuth mentioning MFA.
	_, err = c.AuthWithPassword(context.Background(), "users", "mfa@example.com", "pw")
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitAuth || !strings.Contains(appErr.Message, "MFA") {
		t.Fatalf("expected MFA ExitAuth error, got %v", err)
	}

	// 5. HTTP 403 during login -> ExitAuth.
	_, err = c.AuthWithPassword(context.Background(), "_superusers", "forbidden@example.com", "pw")
	if domain.ExitCodeOf(err) != domain.ExitAuth {
		t.Fatalf("expected ExitAuth for login 403, got %v", err)
	}
}

func TestNestedErrorDataAndRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/collections":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  400,
				"message": "Failed to create collection.",
				"data": map[string]any{
					"fields": map[string]any{
						"2": map[string]any{
							"max": map[string]any{
								"code":    "validation_min",
								"message": "Must be no less than 1.",
							},
						},
					},
				},
			})
		case "/api/collections/projects/records":
			if r.URL.Query().Get("page") == "2" {
				w.Header().Set("Retry-After", "5")
			}
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  429,
				"message": "Too Many Requests.",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithToken("tok", "env"))

	// Nested validation error data is flattened deterministically.
	err := c.doJSON(context.Background(), http.MethodPost, "/api/collections", nil, map[string]any{}, nil, authModeExplicitToken, "su")
	if domain.ExitCodeOf(err) != domain.ExitUsage {
		t.Fatalf("expected ExitUsage, got %v", err)
	}
	if !strings.Contains(err.Error(), "fields.2.max: Must be no less than 1.") {
		t.Fatalf("expected nested error detail in message, got %q", err.Error())
	}

	// HTTP 429 with Retry-After header.
	_, err = c.ListProjects(context.Background(), 2, 10, "slug")
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitNetwork || appErr.Code != "rate_limited" {
		t.Fatalf("expected rate_limited ExitNetwork, got %v", err)
	}
	if !strings.Contains(appErr.Hint, "retry after 5") {
		t.Fatalf("expected Retry-After hint, got %q", appErr.Hint)
	}

	// HTTP 429 without Retry-After header.
	_, err = c.ListProjects(context.Background(), 1, 10, "slug")
	appErr, ok = domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitNetwork || appErr.Code != "rate_limited" {
		t.Fatalf("expected rate_limited ExitNetwork, got %v", err)
	}
	if strings.Contains(appErr.Hint, "retry after") {
		t.Fatalf("did not expect Retry-After prefix when header missing, got %q", appErr.Hint)
	}
}

func TestJWTClaimsRefreshableAndCollectionID(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	nonRefreshableTok := makeTestJWTWithClaims(map[string]any{
		"exp":          now.Add(2 * time.Hour).Unix(),
		"collectionId": "_pb_users_auth_",
		"refreshable":  false,
	})
	refreshableTok := makeTestJWTWithClaims(map[string]any{
		"exp":          now.Add(2 * time.Hour).Unix(),
		"collectionId": "_pb_users_auth_",
		"refreshable":  true,
	})
	freshTok := makeTestJWTWithClaims(map[string]any{
		"exp":          now.Add(72 * time.Hour).Unix(),
		"collectionId": "_pb_users_auth_",
		"refreshable":  true,
	})

	var refreshPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/auth-refresh") {
			refreshPaths = append(refreshPaths, r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  freshTok,
				"record": map[string]any{"id": "usr_1", "email": "agent@example.com"},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	// 1. Non-refreshable JWT near expiry skips auth-refresh and onTokenUpdate.
	updated := false
	c1, err := NewClient(srv.URL,
		WithToken(nonRefreshableTok, "config"),
		WithClock(func() time.Time { return now }),
		WithTokenUpdater(func(domain.AuthSession) error {
			updated = true
			return nil
		}),
	)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := c1.EnsureAuth(context.Background()); err != nil {
		t.Fatalf("EnsureAuth non-refreshable failed: %v", err)
	}
	if len(refreshPaths) != 0 || updated {
		t.Fatalf("expected no refresh/update for non-refreshable token, refreshPaths=%v updated=%v", refreshPaths, updated)
	}

	// 2. Refreshable JWT uses collectionId claim in auth-refresh path.
	c2, err := NewClient(srv.URL,
		WithToken(refreshableTok, "config"),
		WithClock(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if err := c2.EnsureAuth(context.Background()); err != nil {
		t.Fatalf("EnsureAuth refreshable failed: %v", err)
	}
	wantPath := "/api/collections/_pb_users_auth_/auth-refresh"
	if len(refreshPaths) != 1 || refreshPaths[0] != wantPath {
		t.Fatalf("refreshPaths = %v, want [%s]", refreshPaths, wantPath)
	}
}

func TestCollectionRuleNullabilityAndCascadeDeleteOmitEmpty(t *testing.T) {
	// null rule unmarshals to nil and marshals back as null; "" stays non-nil "".
	var col pbCollection
	input := `{"name":"locked_col","type":"base","listRule":null,"viewRule":"","createRule":"@request.auth.id != ''","updateRule":null,"deleteRule":null,"fields":[]}`
	if err := json.Unmarshal([]byte(input), &col); err != nil {
		t.Fatalf("unmarshal collection: %v", err)
	}
	if col.ListRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
		t.Fatalf("expected nil for null rules, got list=%v update=%v delete=%v", col.ListRule, col.UpdateRule, col.DeleteRule)
	}
	if col.ViewRule == nil || *col.ViewRule != "" {
		t.Fatalf("expected non-nil empty string for viewRule, got %v", col.ViewRule)
	}

	encoded, err := json.Marshal(col)
	if err != nil {
		t.Fatalf("marshal collection: %v", err)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(encoded, &roundTrip); err != nil {
		t.Fatalf("unmarshal round-trip: %v", err)
	}
	if val, exists := roundTrip["listRule"]; !exists || val != nil {
		t.Fatalf("expected listRule: null in JSON, exists=%v val=%v", exists, val)
	}
	if val, exists := roundTrip["viewRule"]; !exists || val != "" {
		t.Fatalf("expected viewRule: \"\" in JSON, exists=%v val=%v", exists, val)
	}

	// CanonicalCollections omits cascadeDelete on non-relation fields, sets false on memories.project,
	// true on attachments.memory, protected: true only on file fields, and onlyInt: true only on size.
	defs := CanonicalCollections("pbc_miaprojects")
	rawDefs, err := json.Marshal(defs)
	if err != nil {
		t.Fatalf("marshal canonical collections: %v", err)
	}
	var decoded []struct {
		Name   string           `json:"name"`
		Fields []map[string]any `json:"fields"`
	}
	if err := json.Unmarshal(rawDefs, &decoded); err != nil {
		t.Fatalf("unmarshal canonical collections: %v", err)
	}
	for _, d := range decoded {
		for _, f := range d.Fields {
			_, hasCascade := f["cascadeDelete"]
			_, hasProtected := f["protected"]
			_, hasOnlyInt := f["onlyInt"]
			if f["type"] == "relation" {
				wantCascade := d.Name == "attachments" && f["name"] == "memory"
				if !hasCascade || f["cascadeDelete"] != wantCascade {
					t.Fatalf("collection %s relation field %v expected cascadeDelete: %v, got %v", d.Name, f["name"], wantCascade, f["cascadeDelete"])
				}
			} else if hasCascade {
				t.Fatalf("collection %s non-relation field %v should omit cascadeDelete", d.Name, f["name"])
			}
			if f["type"] == "file" {
				if !hasProtected || f["protected"] != true {
					t.Fatalf("collection %s file field %v expected protected: true, got %v", d.Name, f["name"], f["protected"])
				}
			} else if hasProtected {
				t.Fatalf("collection %s non-file field %v should omit protected", d.Name, f["name"])
			}
			if f["type"] == "number" {
				if !hasOnlyInt || f["onlyInt"] != true {
					t.Fatalf("collection %s number field %v expected onlyInt: true, got %v", d.Name, f["name"], f["onlyInt"])
				}
			} else if hasOnlyInt {
				t.Fatalf("collection %s non-number field %v should omit onlyInt", d.Name, f["name"])
			}
		}
	}
}

func TestBatchOperationsAndFallback(t *testing.T) {
	// 1. Batch enabled: 55 items split into 2 batch requests (50 + 5), skipTotal=1 on list queries.
	var (
		batchSizes     []int
		batchMethods   []string
		listSkipTotals []string
		slugSkipTotal  string
		seqDeletes     []string
		remaining      = map[string]bool{}
	)
	for i := 1; i <= 55; i++ {
		remaining[fmt.Sprintf("m%02d", i)] = true
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == projectsRecordsPath:
			slugSkipTotal = r.URL.Query().Get("skipTotal")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 1, "totalItems": -1, "totalPages": -1,
				"items": []map[string]any{{"id": "p1", "slug": "mia", "created": "2026-12-20 10:00:00.000Z", "updated": "2026-12-20 10:00:00.000Z"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == memoriesRecordsPath:
			listSkipTotals = append(listSkipTotals, r.URL.Query().Get("skipTotal"))
			var items []map[string]any
			ids := make([]string, 0, len(remaining))
			for id := range remaining {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				items = append(items, map[string]any{"id": id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 500, "totalItems": -1, "totalPages": -1, "items": items,
			})
		case r.Method == http.MethodPost && r.URL.Path == batchPath:
			var payload struct {
				Requests []pbBatchRequest `json:"requests"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			batchSizes = append(batchSizes, len(payload.Requests))
			res := make([]pbBatchResponseItem, 0, len(payload.Requests))
			for _, req := range payload.Requests {
				batchMethods = append(batchMethods, req.Method)
				id := strings.TrimPrefix(req.URL, memoriesRecordsPath+"/")
				if req.Method == http.MethodDelete || req.Method == http.MethodPatch {
					delete(remaining, id)
				}
				res = append(res, pbBatchResponseItem{Status: http.StatusOK, Body: json.RawMessage(`{}`)})
			}
			_ = json.NewEncoder(w).Encode(res)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithToken("tok", "env"))
	if _, err := c.GetProjectBySlug(context.Background(), "mia"); err != nil {
		t.Fatalf("GetProjectBySlug failed: %v", err)
	}
	if slugSkipTotal != "1" {
		t.Fatalf("expected skipTotal=1 on GetProjectBySlug, got %q", slugSkipTotal)
	}

	deleted, err := c.DeleteProjectMemories(context.Background(), "p1")
	if err != nil || deleted != 55 {
		t.Fatalf("DeleteProjectMemories = %d, err = %v; want 55", deleted, err)
	}
	if !reflect.DeepEqual(batchSizes, []int{50, 5}) {
		t.Fatalf("batchSizes = %v, want [50 5]", batchSizes)
	}
	if len(listSkipTotals) != 2 || listSkipTotals[0] != "1" || listSkipTotals[1] != "1" {
		t.Fatalf("listSkipTotals = %v, want [1 1]", listSkipTotals)
	}

	// OrphanProjectMemories uses PATCH in /api/batch with {"project":""}.
	remaining["m_a"] = true
	remaining["m_b"] = true
	batchSizes = nil
	batchMethods = nil
	orphaned, err := c.OrphanProjectMemories(context.Background(), "p1")
	if err != nil || orphaned != 2 {
		t.Fatalf("OrphanProjectMemories = %d, err = %v; want 2", orphaned, err)
	}
	if !reflect.DeepEqual(batchSizes, []int{2}) || !reflect.DeepEqual(batchMethods, []string{http.MethodPatch, http.MethodPatch}) {
		t.Fatalf("orphan batchSizes=%v methods=%v", batchSizes, batchMethods)
	}

	// DeleteMemories uses /api/batch when enabled.
	batchSizes = nil
	batchMethods = nil
	if err := c.DeleteMemories(context.Background(), []string{"x1", "x2"}); err != nil {
		t.Fatalf("DeleteMemories failed: %v", err)
	}
	if !reflect.DeepEqual(batchSizes, []int{2}) || !reflect.DeepEqual(batchMethods, []string{http.MethodDelete, http.MethodDelete}) {
		t.Fatalf("DeleteMemories batchSizes=%v methods=%v", batchSizes, batchMethods)
	}

	// 2. Inner 404 inside /api/batch HTTP 400 maps to ExitNotFound.
	srvInner404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  400,
			"message": "Batch transaction failed.",
			"data": map[string]any{
				"requests": map[string]any{
					"1": map[string]any{
						"code":    "batch_request_failed",
						"message": "Batch request failed.",
						"response": map[string]any{
							"status":  404,
							"message": "The requested resource wasn't found.",
							"data":    map[string]any{},
						},
					},
				},
			},
		})
	}))
	defer srvInner404.Close()
	c404, _ := NewClient(srvInner404.URL, WithToken("tok", "env"))
	if err := c404.DeleteMemories(context.Background(), []string{"a", "b"}); domain.ExitCodeOf(err) != domain.ExitNotFound {
		t.Fatalf("expected ExitNotFound for inner batch 404, got %v", err)
	}

	// 3. Batch disabled (HTTP 403): falls back sequentially and remembers batchDisabled.
	batchHits := 0
	srvDisabled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == batchPath {
			batchHits++
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": 403, "message": "Batch requests are not allowed."})
			return
		}
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, memoriesRecordsPath+"/") {
			seqDeletes = append(seqDeletes, strings.TrimPrefix(r.URL.Path, memoriesRecordsPath+"/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvDisabled.Close()
	cDis, _ := NewClient(srvDisabled.URL, WithToken("tok", "env"))
	if err := cDis.DeleteMemories(context.Background(), []string{"d1", "d2"}); err != nil {
		t.Fatalf("DeleteMemories fallback failed: %v", err)
	}
	if err := cDis.DeleteMemories(context.Background(), []string{"d3", "d4"}); err != nil {
		t.Fatalf("second DeleteMemories fallback failed: %v", err)
	}
	if batchHits != 1 {
		t.Fatalf("expected batchHits=1 after caching batchDisabled, got %d", batchHits)
	}
	if !reflect.DeepEqual(seqDeletes, []string{"d1", "d2", "d3", "d4"}) {
		t.Fatalf("seqDeletes = %v, want [d1 d2 d3 d4]", seqDeletes)
	}

	// 4. validation_length_out_of_range on data.requests falls back sequentially.
	var lenFallbackDeletes []string
	srvLenErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == batchPath {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  400,
				"message": "Invalid batch request data.",
				"data": map[string]any{
					"requests": map[string]any{
						"code":    "validation_length_out_of_range",
						"message": "The length must be between 0 and 1.",
					},
				},
			})
			return
		}
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, memoriesRecordsPath+"/") {
			lenFallbackDeletes = append(lenFallbackDeletes, strings.TrimPrefix(r.URL.Path, memoriesRecordsPath+"/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvLenErr.Close()
	cLen, _ := NewClient(srvLenErr.URL, WithToken("tok", "env"))
	if err := cLen.DeleteMemories(context.Background(), []string{"l1", "l2"}); err != nil {
		t.Fatalf("DeleteMemories length fallback failed: %v", err)
	}
	if !reflect.DeepEqual(lenFallbackDeletes, []string{"l1", "l2"}) {
		t.Fatalf("lenFallbackDeletes = %v, want [l1 l2]", lenFallbackDeletes)
	}
}

func TestGetMemoriesMultiID(t *testing.T) {
	var (
		listCalls int
		gotQuery  url.Values
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == memoriesRecordsPath {
			listCalls++
			gotQuery = r.URL.Query()
			// Return items in reverse order to verify caller ordering is preserved.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 2, "totalItems": -1, "totalPages": -1,
				"items": []map[string]any{
					{"id": "m2", "project": "p1", "title": "Two", "content": "Body 2", "tags": []string{}, "expand": map[string]any{"project": map[string]any{"slug": "mia"}}},
					{"id": "m1", "project": "", "title": "One", "content": "Body 1", "tags": []string{"g"}},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithToken("tok", "env"))

	items, err := c.GetMemories(context.Background(), []string{"m1", "m2", "m1"})
	if err != nil {
		t.Fatalf("GetMemories failed: %v", err)
	}
	if listCalls != 1 {
		t.Fatalf("expected 1 list call, got %d", listCalls)
	}
	if gotQuery.Get("skipTotal") != "1" || gotQuery.Get("expand") != memoryExpand {
		t.Fatalf("unexpected query params: %v", gotQuery)
	}
	if gotQuery.Get("filter") != "id = 'm1' || id = 'm2'" {
		t.Fatalf("unexpected filter: %q", gotQuery.Get("filter"))
	}
	if len(items) != 3 || items[0].ID != "m1" || items[1].ID != "m2" || items[2].ID != "m1" {
		t.Fatalf("unexpected item ordering: %+v", items)
	}
	if items[0].ContentValue() != "Body 1" || items[1].ProjectSlug != "mia" {
		t.Fatalf("unexpected memory contents: %+v", items)
	}

	// Missing ID returns ExitNotFound.
	if _, err := c.GetMemories(context.Background(), []string{"m1", "missing"}); domain.ExitCodeOf(err) != domain.ExitNotFound {
		t.Fatalf("expected ExitNotFound for missing ID, got %v", err)
	}
}

func TestAttachmentClientLifecycleAndReauth(t *testing.T) {
	loginCalls := 0
	uploadAttempts := 0
	batchDeletes := 0
	var lastDownloadToken string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/users/auth-with-password":
			loginCalls++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "fresh-tok", "record": map[string]any{"id": "u1"}})
		case r.Method == http.MethodPost && r.URL.Path == attachmentsRecordsPath:
			uploadAttempts++
			if r.Header.Get("Authorization") != "fresh-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "unauthorized"})
				return
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.FormValue("filename") == "dup.txt" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"message": "Failed to create record.",
					"data":    map[string]any{"filename": map[string]any{"code": "validation_not_unique", "message": "Value must be unique."}},
				})
				return
			}
			f, hdr, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = f.Close()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "att_1", "collectionId": "pbc_miaattachments", "memory": r.FormValue("memory"),
				"file": "stored_" + hdr.Filename, "filename": r.FormValue("filename"),
				"source_path": r.FormValue("source_path"), "description": r.FormValue("description"),
				"size": 11, "mime_type": r.FormValue("mime_type"),
				"created": "2026-12-22 10:00:00.000Z", "updated": "2026-12-22 10:00:00.000Z",
			})
		case r.Method == http.MethodPatch && r.URL.Path == attachmentsRecordsPath+"/att_1":
			w.Header().Set("Content-Type", "application/json")
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseMultipartForm(1 << 20)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "att_1", "collectionId": "pbc_miaattachments", "memory": "m1",
					"file": "replaced_note.txt", "filename": r.FormValue("filename"),
					"source_path": r.FormValue("source_path"), "description": r.FormValue("description"),
					"size": 8, "mime_type": r.FormValue("mime_type"),
					"created": "2026-12-22 10:00:00.000Z", "updated": "2026-12-22 11:00:00.000Z",
				})
				return
			}
			var patch map[string]any
			_ = json.NewDecoder(r.Body).Decode(&patch)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "att_1", "collectionId": "pbc_miaattachments", "memory": "m1",
				"file": "replaced_note.txt", "filename": patch["filename"],
				"description": patch["description"], "size": 8, "mime_type": "text/plain",
				"created": "2026-12-22 10:00:00.000Z", "updated": "2026-12-22 12:00:00.000Z",
			})
		case r.Method == http.MethodPost && r.URL.Path == filesTokenPath:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "file-tok-123"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/files/pbc_miaattachments/att_1/stored_note.txt":
			lastDownloadToken = r.URL.Query().Get("token")
			if lastDownloadToken != "file-tok-123" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("hello world"))
		case r.Method == http.MethodPost && r.URL.Path == batchPath:
			batchDeletes++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]pbBatchResponseItem{
				{Status: http.StatusOK, Body: json.RawMessage(`{}`)},
				{Status: http.StatusOK, Body: json.RawMessage(`{}`)},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, WithToken("stale-tok", "config"), WithEnvCredentials("a@b.com", "pw"))

	// 1. Multipart upload retries once after 401 reauth.
	att, err := c.CreateAttachment(context.Background(), UploadAttachmentInput{
		MemoryID: "m1", Filename: "note.txt", SourcePath: "docs/note.txt", Description: "first",
		MimeType: "text/plain", Size: 11, Reader: strings.NewReader("hello world"),
	})
	if err != nil {
		t.Fatalf("CreateAttachment failed: %v", err)
	}
	if loginCalls != 1 || uploadAttempts != 2 || att.ID != "att_1" || att.StoredFile != "stored_note.txt" {
		t.Fatalf("unexpected upload result: login=%d attempts=%d att=%+v", loginCalls, uploadAttempts, att)
	}

	// 2. Duplicate filename maps to ExitConflict with helpful hint.
	_, err = c.CreateAttachment(context.Background(), UploadAttachmentInput{
		MemoryID: "m1", Filename: "dup.txt", MimeType: "text/plain", Size: 3, Reader: strings.NewReader("dup"),
	})
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.ExitCode != domain.ExitConflict || !strings.Contains(appErr.Hint, "--replace") {
		t.Fatalf("expected ExitConflict with --replace hint, got %v", err)
	}

	// 3. Download protected file fetches short-lived token and streams bytes.
	var dst strings.Builder
	if err := c.DownloadAttachment(context.Background(), att, "", &dst); err != nil {
		t.Fatalf("DownloadAttachment failed: %v", err)
	}
	if lastDownloadToken != "file-tok-123" || dst.String() != "hello world" {
		t.Fatalf("unexpected download: tok=%q body=%q", lastDownloadToken, dst.String())
	}

	// 4. ReplaceAttachment patches in place.
	rep, err := c.ReplaceAttachment(context.Background(), att.ID, UploadAttachmentInput{
		Filename: "note.txt", SourcePath: "docs/note.txt", Description: "v2",
		MimeType: "text/plain", Size: 8, Reader: strings.NewReader("replaced"),
	}, true)
	if err != nil || rep.ID != "att_1" || rep.Description != "v2" {
		t.Fatalf("ReplaceAttachment failed: rep=%+v err=%v", rep, err)
	}

	// 5. UpdateAttachment updates metadata via JSON PATCH.
	upd, err := c.UpdateAttachment(context.Background(), att.ID, AttachmentPatch{
		Filename: strPtr("renamed.txt"), Description: strPtr("meta"),
	})
	if err != nil || upd.Filename != "renamed.txt" || upd.Description != "meta" {
		t.Fatalf("UpdateAttachment failed: upd=%+v err=%v", upd, err)
	}

	// 6. DeleteAttachments uses /api/batch for multiple IDs.
	if err := c.DeleteAttachments(context.Background(), []string{"att_1", "att_2"}); err != nil {
		t.Fatalf("DeleteAttachments failed: %v", err)
	}
	if batchDeletes != 1 {
		t.Fatalf("expected batchDeletes=1, got %d", batchDeletes)
	}
}
