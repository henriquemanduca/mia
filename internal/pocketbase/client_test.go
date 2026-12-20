package pocketbase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/henrique/mia/internal/domain"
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
	if !rep1.UserCreated || rep1.Collections[1].Status != "created" || rep1.Collections[2].Status != "created" {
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
	if rep2.Collections[1].Status != "exists" || rep2.Collections[2].Status != "exists" {
		t.Fatalf("unexpected second report: %+v", rep2)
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
