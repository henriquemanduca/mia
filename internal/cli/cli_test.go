package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquemanduca/mia/internal/domain"
)

type mockPB struct {
	mu              sync.Mutex
	server          *httptest.Server
	collections     map[string]map[string]any
	users           map[string]map[string]any
	projects        map[string]map[string]any
	memories        map[string]map[string]any
	attachments     map[string]map[string]any
	attachmentBytes map[string][]byte
	failUploadName  string
	fileToken       string
	suToken         string
	userToken       string
	expiredTok      string
	nextID          int
	now             time.Time
}

func testJWT(exp time.Time, sub string) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"sub":%q}`, exp.Unix(), sub)))
	return h + "." + p + ".sig"
}

func newMockPB(t *testing.T) *mockPB {
	t.Helper()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	m := &mockPB{
		collections: map[string]map[string]any{
			"users": {"id": "_pb_users_auth_", "name": "users", "type": "auth"},
		},
		users:           map[string]map[string]any{},
		projects:        map[string]map[string]any{},
		memories:        map[string]map[string]any{},
		attachments:     map[string]map[string]any{},
		attachmentBytes: map[string][]byte{},
		fileToken:       "mock-file-token",
		suToken:         testJWT(now.Add(24*time.Hour), "su_1"),
		userToken:       testJWT(now.Add(72*time.Hour), "usr_1"),
		expiredTok:      testJWT(now.Add(-2*time.Hour), "usr_1"),
		now:             now,
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockPB) id(prefix string) string {
	m.nextID++
	return fmt.Sprintf("%s_%d", prefix, m.nextID)
}

func (m *mockPB) isAuthed(r *http.Request) bool {
	tok := r.Header.Get("Authorization")
	return tok != "" && (tok == m.userToken || tok == m.suToken)
}

func (m *mockPB) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	defer m.mu.Unlock()

	p := r.URL.Path
	switch {
	case r.Method == http.MethodPost && p == "/api/collections/_superusers/auth-with-password":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["identity"] == "admin@example.com" && body["password"] == "adminpass" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  m.suToken,
				"record": map[string]any{"id": "su_1", "email": body["identity"]},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "Failed to authenticate."})

	case r.Method == http.MethodPost && p == "/api/collections/users/auth-with-password":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		u, ok := m.users[body["identity"]]
		if !ok || u["password"] != body["password"] {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Failed to authenticate."})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":  m.userToken,
			"record": map[string]any{"id": u["id"], "email": u["email"]},
		})

	case r.Method == http.MethodPost && p == "/api/collections/users/auth-refresh":
		if r.Header.Get("Authorization") != m.userToken {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Unauthorized"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":  m.userToken,
			"record": map[string]any{"id": "usr_1", "email": "agent@example.com"},
		})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/api/collections/") && !strings.Contains(strings.TrimPrefix(p, "/api/collections/"), "/"):
		if r.Header.Get("Authorization") != m.suToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		name := strings.TrimPrefix(p, "/api/collections/")
		col, ok := m.collections[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(col)

	case r.Method == http.MethodPost && p == "/api/collections":
		if r.Header.Get("Authorization") != m.suToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var col map[string]any
		_ = json.NewDecoder(r.Body).Decode(&col)
		name, _ := col["name"].(string)
		m.collections[name] = col
		_ = json.NewEncoder(w).Encode(col)

	case r.Method == http.MethodPatch && strings.HasPrefix(p, "/api/collections/") && !strings.Contains(strings.TrimPrefix(p, "/api/collections/"), "/"):
		if r.Header.Get("Authorization") != m.suToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		target := strings.TrimPrefix(p, "/api/collections/")
		var col map[string]any
		_ = json.NewDecoder(r.Body).Decode(&col)
		for name, existing := range m.collections {
			if existing["id"] == target || name == target {
				m.collections[name] = col
				_ = json.NewEncoder(w).Encode(col)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})

	case r.Method == http.MethodPost && p == "/api/collections/users/records":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		email, _ := body["email"].(string)
		id := m.id("usr")
		m.users[email] = map[string]any{"id": id, "email": email, "password": body["password"]}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "email": email})

	case p == "/api/collections/projects/records":
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Unauthorized"})
			return
		}
		switch r.Method {
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			slug, _ := body["slug"].(string)
			for _, existing := range m.projects {
				if existing["slug"] == slug {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"message": "Failed to create record.",
						"data":    map[string]any{"slug": map[string]any{"code": "validation_not_unique", "message": "Value must be unique."}},
					})
					return
				}
			}
			id := m.id("proj")
			rec := map[string]any{
				"id": id, "slug": slug, "name": body["name"], "description": body["description"],
				"created": "2026-12-20 12:00:00.000Z", "updated": "2026-12-20 12:00:00.000Z",
			}
			m.projects[id] = rec
			_ = json.NewEncoder(w).Encode(rec)
		case http.MethodGet:
			filter := r.URL.Query().Get("filter")
			var items []map[string]any
			for _, rec := range m.projects {
				if filter != "" && strings.HasPrefix(filter, "slug = '") {
					slug := strings.TrimSuffix(strings.TrimPrefix(filter, "slug = '"), "'")
					if rec["slug"] != slug {
						continue
					}
				}
				items = append(items, rec)
			}
			sort.Slice(items, func(i, j int) bool {
				return items[i]["slug"].(string) < items[j]["slug"].(string)
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 50, "totalItems": len(items), "totalPages": 1, "items": items,
			})
		}

	case strings.HasPrefix(p, "/api/collections/projects/records/"):
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(p, "/api/collections/projects/records/")
		rec, ok := m.projects[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
			return
		}
		switch r.Method {
		case http.MethodPatch:
			var patch map[string]any
			_ = json.NewDecoder(r.Body).Decode(&patch)
			for k, v := range patch {
				rec[k] = v
			}
			_ = json.NewEncoder(w).Encode(rec)
		case http.MethodDelete:
			delete(m.projects, id)
			w.WriteHeader(http.StatusNoContent)
		}

	case p == "/api/collections/memories/records":
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Unauthorized"})
			return
		}
		switch r.Method {
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := m.id("mem")
			rec := map[string]any{
				"id": id, "project": body["project"], "title": body["title"], "content": body["content"], "tags": body["tags"],
				"created": "2026-12-20 12:00:00.000Z", "updated": "2026-12-20 12:00:00.000Z",
			}
			m.memories[id] = rec
			_ = json.NewEncoder(w).Encode(m.expandMemory(rec, false))
		case http.MethodGet:
			filter := r.URL.Query().Get("filter")
			fields := r.URL.Query().Get("fields")
			omitContent := fields != ""
			var items []map[string]any
			for _, rec := range m.memories {
				if !m.matchMemoryFilter(rec, filter) {
					continue
				}
				items = append(items, m.expandMemory(rec, omitContent))
			}
			sort.Slice(items, func(i, j int) bool {
				return items[i]["id"].(string) < items[j]["id"].(string)
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 20, "totalItems": len(items), "totalPages": 1, "items": items,
			})
		}

	case strings.HasPrefix(p, "/api/collections/memories/records/"):
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(p, "/api/collections/memories/records/")
		rec, ok := m.memories[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(m.expandMemory(rec, false))
		case http.MethodPatch:
			var patch map[string]any
			_ = json.NewDecoder(r.Body).Decode(&patch)
			for k, v := range patch {
				rec[k] = v
			}
			_ = json.NewEncoder(w).Encode(m.expandMemory(rec, false))
		case http.MethodDelete:
			delete(m.memories, id)
			// Cascade delete linked attachments.
			for attID, att := range m.attachments {
				if att["memory"] == id {
					delete(m.attachments, attID)
					delete(m.attachmentBytes, attID)
				}
			}
			w.WriteHeader(http.StatusNoContent)
		}

	case p == "/api/collections/attachments/records":
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Unauthorized"})
			return
		}
		switch r.Method {
		case http.MethodPost:
			if err := r.ParseMultipartForm(32 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "invalid multipart"})
				return
			}
			memID := r.FormValue("memory")
			filename := r.FormValue("filename")
			if m.failUploadName != "" && filename == m.failUploadName {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "simulated upload failure"})
				return
			}
			for _, existing := range m.attachments {
				if existing["memory"] == memID && existing["filename"] == filename {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"message": "Failed to create record.",
						"data":    map[string]any{"filename": map[string]any{"code": "validation_not_unique", "message": "Value must be unique."}},
					})
					return
				}
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(f)
			_ = f.Close()
			sizeVal, _ := strconv.ParseInt(r.FormValue("size"), 10, 64)
			id := m.id("att")
			stored := fmt.Sprintf("stored_%s_%s", id, filename)
			rec := map[string]any{
				"id":           id,
				"collectionId": "pbc_miaattachments",
				"memory":       memID,
				"file":         stored,
				"filename":     filename,
				"source_path":  r.FormValue("source_path"),
				"description":  r.FormValue("description"),
				"size":         sizeVal,
				"mime_type":    r.FormValue("mime_type"),
				"created":      "2026-12-22 12:00:00.000Z",
				"updated":      "2026-12-22 12:00:00.000Z",
			}
			m.attachments[id] = rec
			m.attachmentBytes[id] = data
			_ = json.NewEncoder(w).Encode(rec)

		case http.MethodGet:
			filter := r.URL.Query().Get("filter")
			var items []map[string]any
			for _, rec := range m.attachments {
				if !m.matchAttachmentFilter(rec, filter) {
					continue
				}
				items = append(items, rec)
			}
			sort.Slice(items, func(i, j int) bool {
				return items[i]["id"].(string) < items[j]["id"].(string)
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"page": 1, "perPage": 50, "totalItems": len(items), "totalPages": 1, "items": items,
			})
		}

	case strings.HasPrefix(p, "/api/collections/attachments/records/"):
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(p, "/api/collections/attachments/records/")
		rec, ok := m.attachments[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(rec)
		case http.MethodPatch:
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseMultipartForm(32 << 20)
				if f, _, err := r.FormFile("file"); err == nil {
					data, _ := io.ReadAll(f)
					_ = f.Close()
					m.attachmentBytes[id] = data
				}
				for _, k := range []string{"filename", "source_path", "mime_type"} {
					if r.MultipartForm.Value != nil {
						if vals, exists := r.MultipartForm.Value[k]; exists && len(vals) > 0 {
							rec[k] = vals[0]
						}
					}
				}
				if vals, exists := r.MultipartForm.Value["description"]; exists && len(vals) > 0 {
					rec["description"] = vals[0]
				}
				if vals, exists := r.MultipartForm.Value["size"]; exists && len(vals) > 0 {
					sz, _ := strconv.ParseInt(vals[0], 10, 64)
					rec["size"] = sz
				}
				rec["file"] = fmt.Sprintf("stored_%s_%s", id, rec["filename"])
				rec["updated"] = "2026-12-22 13:00:00.000Z"
				_ = json.NewEncoder(w).Encode(rec)
				return
			}
			var patch map[string]any
			_ = json.NewDecoder(r.Body).Decode(&patch)
			if newName, has := patch["filename"].(string); has {
				for otherID, other := range m.attachments {
					if otherID != id && other["memory"] == rec["memory"] && other["filename"] == newName {
						w.WriteHeader(http.StatusBadRequest)
						_ = json.NewEncoder(w).Encode(map[string]any{
							"message": "Failed to update record.",
							"data":    map[string]any{"filename": map[string]any{"code": "validation_not_unique", "message": "Value must be unique."}},
						})
						return
					}
				}
			}
			for k, v := range patch {
				rec[k] = v
			}
			rec["updated"] = "2026-12-22 13:00:00.000Z"
			_ = json.NewEncoder(w).Encode(rec)
		case http.MethodDelete:
			delete(m.attachments, id)
			delete(m.attachmentBytes, id)
			w.WriteHeader(http.StatusNoContent)
		}

	case r.Method == http.MethodPost && p == "/api/files/token":
		if !m.isAuthed(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": m.fileToken})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/api/files/"):
		if r.URL.Query().Get("token") != m.fileToken {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "missing or invalid file token"})
			return
		}
		parts := strings.Split(strings.TrimPrefix(p, "/api/files/"), "/")
		if len(parts) != 3 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		attID := parts[1]
		data, ok := m.attachmentBytes[attID]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *mockPB) expandMemory(rec map[string]any, omitContent bool) map[string]any {
	cp := map[string]any{
		"id":      rec["id"],
		"project": rec["project"],
		"title":   rec["title"],
		"tags":    rec["tags"],
		"created": rec["created"],
		"updated": rec["updated"],
	}
	if !omitContent {
		cp["content"] = rec["content"]
	}
	expand := map[string]any{}
	if pid, _ := rec["project"].(string); pid != "" {
		if proj, ok := m.projects[pid]; ok {
			expand["project"] = map[string]any{"slug": proj["slug"], "name": proj["name"]}
		}
	}
	memID, _ := rec["id"].(string)
	var atts []map[string]any
	for _, a := range m.attachments {
		if a["memory"] == memID {
			if omitContent {
				atts = append(atts, map[string]any{"id": a["id"]})
			} else {
				atts = append(atts, a)
			}
		}
	}
	sort.Slice(atts, func(i, j int) bool {
		return atts[i]["id"].(string) < atts[j]["id"].(string)
	})
	if len(atts) > 0 {
		expand["attachments_via_memory"] = atts
	}
	if len(expand) > 0 {
		cp["expand"] = expand
	}
	return cp
}

var (
	reProjOnly   = regexp.MustCompile(`^project = '([^']+)'`)
	reProjGlobal = regexp.MustCompile(`\(project = '([^']+)' \|\| project = ''\)`)
	reTag        = regexp.MustCompile(`tags ~ '"([^"]+)"'`)
	reSearch     = regexp.MustCompile(`\(title ~ '([^']+)' \|\| content ~ '[^']+' \|\| tags ~ '[^']+'(?: \|\| attachments_via_memory\.filename ~ '[^']+' \|\| attachments_via_memory\.description ~ '[^']+' \|\| attachments_via_memory\.source_path ~ '[^']+')?\)`)
	reIDClause   = regexp.MustCompile(`id = '([^']+)'`)
	reAttMem     = regexp.MustCompile(`memory = '([^']+)'`)
	reAttName    = regexp.MustCompile(`filename = '([^']+)'`)
)

func (m *mockPB) matchAttachmentFilter(rec map[string]any, filter string) bool {
	if filter == "" {
		return true
	}
	if mm := reAttMem.FindStringSubmatch(filter); len(mm) == 2 {
		if rec["memory"] != mm[1] {
			return false
		}
	}
	if mn := reAttName.FindStringSubmatch(filter); len(mn) == 2 {
		if rec["filename"] != mn[1] {
			return false
		}
	}
	return true
}

func (m *mockPB) matchMemoryFilter(rec map[string]any, filter string) bool {
	if filter == "" {
		return true
	}
	if strings.Contains(filter, "id = '") {
		id, _ := rec["id"].(string)
		for _, mid := range reIDClause.FindAllStringSubmatch(filter, -1) {
			if id == mid[1] {
				return true
			}
		}
		return false
	}
	pid, _ := rec["project"].(string)
	if strings.Contains(filter, "project = ''") && !strings.Contains(filter, "||") {
		if pid != "" {
			return false
		}
	} else if mg := reProjGlobal.FindStringSubmatch(filter); len(mg) == 2 {
		if pid != mg[1] && pid != "" {
			return false
		}
	} else if mp := reProjOnly.FindStringSubmatch(filter); len(mp) == 2 {
		if pid != mp[1] {
			return false
		}
	}

	tagsJSON, _ := json.Marshal(rec["tags"])
	for _, mt := range reTag.FindAllStringSubmatch(filter, -1) {
		if !strings.Contains(string(tagsJSON), `"`+mt[1]+`"`) {
			return false
		}
	}

	title, _ := rec["title"].(string)
	content, _ := rec["content"].(string)
	var attHay strings.Builder
	memID, _ := rec["id"].(string)
	for _, a := range m.attachments {
		if a["memory"] == memID {
			attHay.WriteByte(' ')
			attHay.WriteString(fmt.Sprint(a["filename"]))
			attHay.WriteByte(' ')
			attHay.WriteString(fmt.Sprint(a["description"]))
			attHay.WriteByte(' ')
			attHay.WriteString(fmt.Sprint(a["source_path"]))
		}
	}
	hay := strings.ToLower(title + " " + content + " " + string(tagsJSON) + attHay.String())
	for _, ms := range reSearch.FindAllStringSubmatch(filter, -1) {
		if !strings.Contains(hay, strings.ToLower(ms[1])) {
			return false
		}
	}
	return true
}

type cliRunner struct {
	cfgPath string
	workDir string
	env     map[string]string
	now     time.Time
}

func (r *cliRunner) run(t *testing.T, stdin string, isTTY bool, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	app := NewApp(
		WithIO(strings.NewReader(stdin), &out, &errBuf),
		WithIsStdinTTY(func() bool { return isTTY }),
		WithGetwd(func() (string, error) { return r.workDir, nil }),
		WithEnv(func(k string) (string, bool) {
			v, ok := r.env[k]
			return v, ok
		}),
		WithHomeDir(func() (string, error) { return filepath.Dir(r.cfgPath), nil }),
		WithClock(func() time.Time { return r.now }),
	)
	fullArgs := append([]string{"--config", r.cfgPath}, args...)
	code := Execute(context.Background(), app, fullArgs)
	return code, out.String(), errBuf.String()
}

func TestEndToEndCLIWorkflow(t *testing.T) {
	pb := newMockPB(t)
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	workDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runner := &cliRunner{
		cfgPath: cfgPath,
		workDir: workDir,
		env:     map[string]string{},
		now:     pb.now,
	}

	// 1. Setup collections + create user + save URL.
	code, out, errOut := runner.run(t, "adminpass\n", false,
		"setup", "--url", pb.server.URL,
		"--email", "admin@example.com", "--password-stdin",
		"--create-user", "--user-email", "agent@example.com", "--user-password", "userpass123",
		"--save-url",
	)
	if code != domain.ExitOK {
		t.Fatalf("setup failed (%d): %s / %s", code, out, errOut)
	}

	// 2. Auth login.
	code, _, errOut = runner.run(t, "userpass123\n", false,
		"auth", "login", "--email", "agent@example.com", "--password-stdin",
	)
	if code != domain.ExitOK {
		t.Fatalf("auth login failed (%d): %s", code, errOut)
	}

	// 3. Auth status never leaks token.
	code, out, errOut = runner.run(t, "", true, "auth", "status")
	if code != domain.ExitOK {
		t.Fatalf("auth status failed (%d): %s", code, errOut)
	}
	if strings.Contains(out, pb.userToken) || !strings.Contains(out, "status: authenticated") {
		t.Fatalf("unexpected auth status output:\n%s", out)
	}

	// 4. Create project & bind .mia.yaml via init.
	code, _, errOut = runner.run(t, "", true, "project", "create", "alpha", "--name", "Alpha Project")
	if code != domain.ExitOK {
		t.Fatalf("project create failed (%d): %s", code, errOut)
	}
	code, _, errOut = runner.run(t, "", true, "init", "alpha")
	if code != domain.ExitOK {
		t.Fatalf("init failed (%d): %s", code, errOut)
	}

	// 5. Add memories: flag, file, stdin, global.
	code, out, errOut = runner.run(t, "", true, "--json",
		"add", "--title", "ADR PocketBase", "--content", "Use PocketBase v0.23+ for backend storage.", "--tag", "adr,backend",
	)
	if code != domain.ExitOK {
		t.Fatalf("add flag failed (%d): %s", code, errOut)
	}
	var m1 domain.Memory
	if err := json.Unmarshal([]byte(out), &m1); err != nil {
		t.Fatalf("parse added memory JSON: %v", err)
	}

	noteFile := filepath.Join(tmp, "note.txt")
	if err := os.WriteFile(noteFile, []byte("Body loaded from file.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runner.run(t, "", true, "--json",
		"add", "--title", "From File", "--file", noteFile, "--tag", "doc",
	)
	if code != domain.ExitOK {
		t.Fatalf("add file failed (%d): %s", code, errOut)
	}
	var m2 domain.Memory
	_ = json.Unmarshal([]byte(out), &m2)

	code, _, errOut = runner.run(t, "Global guideline content from stdin.\n", false,
		"add", "--title", "Global Style", "--global", "--tag", "style",
	)
	if code != domain.ExitOK {
		t.Fatalf("add global stdin failed (%d): %s", code, errOut)
	}

	// 6. List progressive disclosure: project-only omits global and omits content.
	code, out, errOut = runner.run(t, "", true, "--json", "list")
	if code != domain.ExitOK {
		t.Fatalf("list failed (%d): %s", code, errOut)
	}
	if strings.Contains(out, `"content"`) || strings.Contains(out, "Global Style") || !strings.Contains(out, "ADR PocketBase") {
		t.Fatalf("unexpected project metadata list JSON:\n%s", out)
	}

	// --include-global adds global memory.
	code, out, errOut = runner.run(t, "", true, "list", "--include-global")
	if code != domain.ExitOK {
		t.Fatalf("list --include-global failed (%d): %s", code, errOut)
	}
	if !strings.Contains(out, "Global Style") || !strings.Contains(out, "(global)") || !strings.Contains(out, "(alpha)") {
		t.Fatalf("expected project + global in list:\n%s", out)
	}

	// 7. Search with --snippet.
	code, out, errOut = runner.run(t, "", true, "search", "v0.23+", "--snippet")
	if code != domain.ExitOK {
		t.Fatalf("search failed (%d): %s", code, errOut)
	}
	if !strings.Contains(out, "ADR PocketBase") || !strings.Contains(out, "v0.23+") {
		t.Fatalf("unexpected search snippet output:\n%s", out)
	}

	// 8. Get --raw and multi-ID get.
	code, out, errOut = runner.run(t, "", true, "get", m1.ID, "--raw")
	if code != domain.ExitOK {
		t.Fatalf("get --raw failed (%d): %s", code, errOut)
	}
	if out != "Use PocketBase v0.23+ for backend storage." {
		t.Fatalf("get --raw = %q", out)
	}
	code, out, errOut = runner.run(t, "", true, "--json", "get", m2.ID, m1.ID)
	if code != domain.ExitOK {
		t.Fatalf("multi-ID get failed (%d): %s", code, errOut)
	}
	var multiGot []domain.Memory
	if err := json.Unmarshal([]byte(out), &multiGot); err != nil {
		t.Fatalf("parse multi-ID get JSON: %v", err)
	}
	if len(multiGot) != 2 || multiGot[0].ID != m2.ID || multiGot[1].ID != m1.ID {
		t.Fatalf("unexpected multi-ID get result: %+v", multiGot)
	}

	// 9. Update with non-TTY empty stdin MUST NOT clobber content!
	code, out, errOut = runner.run(t, "", false, "--json",
		"update", m1.ID, "--title", "ADR PocketBase v0.23", "--add-tag", "go", "--remove-tag", "backend",
	)
	if code != domain.ExitOK {
		t.Fatalf("update failed (%d): %s", code, errOut)
	}
	var updated domain.Memory
	_ = json.Unmarshal([]byte(out), &updated)
	if updated.ContentValue() != "Use PocketBase v0.23+ for backend storage." {
		t.Fatalf("update clobbered content: %q", updated.ContentValue())
	}
	if updated.Title != "ADR PocketBase v0.23" {
		t.Fatalf("unexpected updated title: %q", updated.Title)
	}

	// No-op update fails with ExitUsage.
	code, _, _ = runner.run(t, "", false, "update", m1.ID)
	if code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for no-op update, got %d", code)
	}

	// 10. Project delete blocked while memories exist -> --orphan succeeds.
	code, _, _ = runner.run(t, "", true, "project", "delete", "alpha")
	if code != domain.ExitConflict {
		t.Fatalf("expected ExitConflict deleting non-empty project, got %d", code)
	}
	code, _, errOut = runner.run(t, "", true, "project", "delete", "alpha", "--orphan")
	if code != domain.ExitOK {
		t.Fatalf("project delete --orphan failed (%d): %s", code, errOut)
	}
	// Orphaned memories now appear under --global.
	code, out, errOut = runner.run(t, "", true, "list", "--global")
	if code != domain.ExitOK {
		t.Fatalf("list --global after orphan failed (%d): %s", code, errOut)
	}
	if !strings.Contains(out, m1.ID) || !strings.Contains(out, m2.ID) {
		t.Fatalf("expected orphaned memories in --global list:\n%s", out)
	}

	// 11. Delete multiple memories and test --force project delete.
	code, _, errOut = runner.run(t, "", true, "delete", m1.ID, m2.ID)
	if code != domain.ExitOK {
		t.Fatalf("delete memories failed (%d): %s", code, errOut)
	}
	code, _, errOut = runner.run(t, "", true, "project", "create", "beta")
	if code != domain.ExitOK {
		t.Fatalf("create beta failed (%d): %s", code, errOut)
	}
	code, _, errOut = runner.run(t, "", true, "add", "--project", "beta", "--title", "Beta Note", "--content", "delete me")
	if code != domain.ExitOK {
		t.Fatalf("add beta note failed (%d): %s", code, errOut)
	}
	code, _, errOut = runner.run(t, "", true, "project", "delete", "beta", "--force")
	if code != domain.ExitOK {
		t.Fatalf("project delete --force failed (%d): %s", code, errOut)
	}

	// 12. Expired JWT returns ExitAuth (3) with structured JSON error.
	runner.env["MIA_TOKEN"] = pb.expiredTok
	code, _, errOut = runner.run(t, "", true, "--json", "list", "--all")
	if code != domain.ExitAuth {
		t.Fatalf("expected ExitAuth for expired JWT, got %d (stderr: %s)", code, errOut)
	}
	if !strings.Contains(errOut, `"auth_error"`) {
		t.Fatalf("expected JSON auth_error on stderr, got: %s", errOut)
	}
	delete(runner.env, "MIA_TOKEN")

	// 13. Logout clears saved token.
	code, _, errOut = runner.run(t, "", true, "auth", "logout")
	if code != domain.ExitOK {
		t.Fatalf("auth logout failed (%d): %s", code, errOut)
	}
	code, out, _ = runner.run(t, "", true, "auth", "status")
	if code != domain.ExitOK || !strings.Contains(out, "status: unauthenticated") {
		t.Fatalf("expected unauthenticated after logout, got (%d) %s", code, out)
	}

	// 14. Wrong password on login returns ExitAuth (3), not ExitUsage (2).
	code, _, errOut = runner.run(t, "wrongpass\n", false, "--json",
		"auth", "login", "--email", "agent@example.com", "--password-stdin",
	)
	if code != domain.ExitAuth {
		t.Fatalf("expected ExitAuth (3) for wrong password, got %d (stderr: %s)", code, errOut)
	}
	if !strings.Contains(errOut, `"auth_error"`) {
		t.Fatalf("expected JSON auth_error on stderr for wrong password, got: %s", errOut)
	}
}

func TestAttachmentsEndToEndWorkflow(t *testing.T) {
	pb := newMockPB(t)
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	repoDir := filepath.Join(tmp, "repo")
	subDir := filepath.Join(repoDir, "docs")
	outsideDir := filepath.Join(tmp, "outside")
	dlDir := filepath.Join(tmp, "downloads")
	for _, d := range []string{subDir, outsideDir, dlDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	inRepoFile := filepath.Join(subDir, "arch.md")
	outsideFile := filepath.Join(outsideDir, "ext.txt")
	secondInRepo := filepath.Join(repoDir, "notes.txt")
	dupNameDir := filepath.Join(repoDir, "other")
	if err := os.MkdirAll(dupNameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dupNameFile := filepath.Join(dupNameDir, "arch.md")
	failFile := filepath.Join(repoDir, "boom.log")

	if err := os.WriteFile(inRepoFile, []byte("# Architecture v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("outside content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondInRepo, []byte("extra notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dupNameFile, []byte("other arch"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(failFile, []byte("boom"), 0o644); err != nil {
		t.Fatal(err)
	}

	runner := &cliRunner{
		cfgPath: cfgPath,
		workDir: repoDir,
		env:     map[string]string{},
		now:     pb.now,
	}

	// Setup, login, project & init.
	code, _, errOut := runner.run(t, "adminpass\n", false,
		"setup", "--url", pb.server.URL,
		"--email", "admin@example.com", "--password-stdin",
		"--create-user", "--user-email", "agent@example.com", "--user-password", "userpass123",
		"--save-url",
	)
	if code != domain.ExitOK {
		t.Fatalf("setup failed (%d): %s", code, errOut)
	}
	if code, _, errOut = runner.run(t, "userpass123\n", false, "auth", "login", "--email", "agent@example.com", "--password-stdin"); code != domain.ExitOK {
		t.Fatalf("login failed (%d): %s", code, errOut)
	}
	if code, _, errOut = runner.run(t, "", true, "project", "create", "docsproj"); code != domain.ExitOK {
		t.Fatalf("project create failed (%d): %s", code, errOut)
	}
	if code, _, errOut = runner.run(t, "", true, "init", "docsproj"); code != domain.ExitOK {
		t.Fatalf("init failed (%d): %s", code, errOut)
	}

	// 1. mia add --attach rejects duplicate basenames before creating memory.
	code, _, _ = runner.run(t, "", true, "add", "--title", "Bad", "--content", "body", "--attach", inRepoFile, "--attach", dupNameFile)
	if code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for duplicate basenames, got %d", code)
	}
	if len(pb.memories) != 0 {
		t.Fatalf("memory should not have been created on pre-validation failure")
	}

	// 2. mia add --attach uploads in-repo file (relative source_path) and outside file (empty source_path).
	code, out, errOut := runner.run(t, "", true, "--json",
		"add", "--title", "With Files", "--content", "Summary text", "--tag", "doc",
		"--attach", inRepoFile, "--attach", outsideFile,
	)
	if code != domain.ExitOK {
		t.Fatalf("add --attach failed (%d): %s", code, errOut)
	}
	var mem domain.Memory
	if err := json.Unmarshal([]byte(out), &mem); err != nil {
		t.Fatalf("unmarshal memory: %v", err)
	}
	if mem.AttachmentCount != 2 || len(mem.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %+v", mem)
	}
	var archAtt, extAtt domain.Attachment
	for _, a := range mem.Attachments {
		if a.Filename == "arch.md" {
			archAtt = a
		}
		if a.Filename == "ext.txt" {
			extAtt = a
		}
	}
	if archAtt.SourcePath != "docs/arch.md" || extAtt.SourcePath != "" {
		t.Fatalf("unexpected source_path values: arch=%q ext=%q", archAtt.SourcePath, extAtt.SourcePath)
	}

	// 3. Partial remote upload failure keeps memory and reports ID + retry hint.
	pb.failUploadName = "boom.log"
	code, _, errOut = runner.run(t, "", true,
		"add", "--title", "Partial Fail", "--content", "Keep me", "--attach", failFile,
	)
	pb.failUploadName = ""
	if code != domain.ExitNetwork {
		t.Fatalf("expected ExitNetwork on simulated 500 upload failure, got %d (%s)", code, errOut)
	}
	if !strings.Contains(errOut, "was created, but failed to attach") || !strings.Contains(errOut, "mia attachment add") {
		t.Fatalf("expected created memory ID & retry hint in stderr:\n%s", errOut)
	}

	// 4. mia list shows compact count; mia get shows details; --raw omits attachments.
	code, out, errOut = runner.run(t, "", true, "list")
	if code != domain.ExitOK || !strings.Contains(out, "(2 files)") {
		t.Fatalf("expected (2 files) in list output (%d): %s / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "get", mem.ID)
	if code != domain.ExitOK || !strings.Contains(out, "attachments (2):") || !strings.Contains(out, "docs/arch.md") {
		t.Fatalf("expected attachment metadata in get output (%d): %s / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "get", mem.ID, "--raw")
	if code != domain.ExitOK || out != "Summary text" {
		t.Fatalf("get --raw should return only content, got (%d) %q / %s", code, out, errOut)
	}

	// 5. mia attachment add duplicate filename -> ExitConflict (5); --replace updates in-place keeping ID.
	code, _, _ = runner.run(t, "", true, "att", "add", mem.ID, dupNameFile)
	if code != domain.ExitConflict {
		t.Fatalf("expected ExitConflict on duplicate filename, got %d", code)
	}
	// --name allows attaching same basename under a different name.
	code, out, errOut = runner.run(t, "", true, "--json",
		"file", "add", mem.ID, dupNameFile, "--name", "other-arch.md", "--description", "unique-desc-token",
	)
	if code != domain.ExitOK {
		t.Fatalf("attachment add --name failed (%d): %s", code, errOut)
	}
	var otherArch domain.Attachment
	_ = json.Unmarshal([]byte(out), &otherArch)
	if otherArch.Filename != "other-arch.md" || otherArch.Description != "unique-desc-token" {
		t.Fatalf("unexpected otherArch: %+v", otherArch)
	}

	// --name with >1 file fails with ExitUsage.
	code, _, _ = runner.run(t, "", true, "attachment", "add", mem.ID, inRepoFile, secondInRepo, "--name", "x.txt")
	if code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for --name with multiple files, got %d", code)
	}

	// --replace updates archAtt in place keeping the exact same ID.
	if err := os.WriteFile(inRepoFile, []byte("# Architecture v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runner.run(t, "", true, "--json",
		"attachment", "add", mem.ID, inRepoFile, "--replace", "--description", "v2 diagram",
	)
	if code != domain.ExitOK {
		t.Fatalf("attachment replace failed (%d): %s", code, errOut)
	}
	var replaced domain.Attachment
	_ = json.Unmarshal([]byte(out), &replaced)
	if replaced.ID != archAtt.ID || replaced.Description != "v2 diagram" {
		t.Fatalf("expected in-place replace keeping ID %q, got %+v", archAtt.ID, replaced)
	}

	// 6. mia search matches attachment filename, description, and source_path.
	for _, q := range []string{"other-arch.md", "unique-desc-token", "docs/arch.md"} {
		code, out, errOut = runner.run(t, "", true, "search", q)
		if code != domain.ExitOK || !strings.Contains(out, mem.ID) {
			t.Fatalf("search %q should match memory %s, got (%d): %s / %s", q, mem.ID, code, out, errOut)
		}
	}

	// 7. mia attachment update edits metadata; rename conflict returns ExitConflict.
	code, _, _ = runner.run(t, "", true, "attachment", "update", otherArch.ID, "--name", "arch.md")
	if code != domain.ExitConflict {
		t.Fatalf("expected ExitConflict renaming to existing filename, got %d", code)
	}
	code, out, errOut = runner.run(t, "", true, "--json", "attachment", "update", otherArch.ID, "--description", "updated-desc")
	if code != domain.ExitOK || !strings.Contains(out, "updated-desc") {
		t.Fatalf("attachment update failed (%d): %s / %s", code, out, errOut)
	}

	// 8. mia attachment get: --stdout, default cwd, overwrite conflict, --force, batch --memory.
	code, out, errOut = runner.run(t, "", true, "attachment", "get", archAtt.ID, "--stdout")
	if code != domain.ExitOK || out != "# Architecture v2\n" {
		t.Fatalf("attachment get --stdout failed (%d): %q / %s", code, out, errOut)
	}
	targetFile := filepath.Join(dlDir, "arch.md")
	code, _, errOut = runner.run(t, "", true, "attachment", "get", archAtt.ID, "-o", targetFile)
	if code != domain.ExitOK {
		t.Fatalf("attachment get -o failed (%d): %s", code, errOut)
	}
	// Overwrite without --force -> ExitConflict.
	code, _, _ = runner.run(t, "", true, "attachment", "get", archAtt.ID, "-o", targetFile)
	if code != domain.ExitConflict {
		t.Fatalf("expected ExitConflict overwriting existing file, got %d", code)
	}
	// Batch download into dlDir without --force fails fast because arch.md exists.
	code, _, _ = runner.run(t, "", true, "attachment", "get", "--memory", mem.ID, "-o", dlDir)
	if code != domain.ExitConflict {
		t.Fatalf("expected ExitConflict on batch download conflict, got %d", code)
	}
	// Batch download with --force succeeds for all 3 attachments.
	code, out, errOut = runner.run(t, "", true, "--json", "attachment", "get", "--memory", mem.ID, "-o", dlDir, "--force")
	if code != domain.ExitOK {
		t.Fatalf("batch download --force failed (%d): %s", code, errOut)
	}
	var dlResults []domain.DownloadResult
	if err := json.Unmarshal([]byte(out), &dlResults); err != nil || len(dlResults) != 3 {
		t.Fatalf("expected 3 download results, got %v / %s", err, out)
	}

	// 9. mia update --attach alone works without other flags.
	code, out, errOut = runner.run(t, "", true, "--json", "update", mem.ID, "--attach", secondInRepo)
	if code != domain.ExitOK {
		t.Fatalf("update --attach failed (%d): %s", code, errOut)
	}
	var afterUpd domain.Memory
	_ = json.Unmarshal([]byte(out), &afterUpd)
	if afterUpd.AttachmentCount != 4 {
		t.Fatalf("expected 4 attachments after update --attach, got %d", afterUpd.AttachmentCount)
	}

	// 10. mia attachment delete removes one; project delete --orphan preserves remaining; memory delete cascades.
	code, _, errOut = runner.run(t, "", true, "attachment", "delete", otherArch.ID)
	if code != domain.ExitOK {
		t.Fatalf("attachment delete failed (%d): %s", code, errOut)
	}
	code, _, errOut = runner.run(t, "", true, "project", "delete", "docsproj", "--orphan")
	if code != domain.ExitOK {
		t.Fatalf("project delete --orphan failed (%d): %s", code, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "--json", "attachment", "list", mem.ID)
	if code != domain.ExitOK {
		t.Fatalf("attachment list after orphan failed (%d): %s", code, errOut)
	}
	var attPage domain.PageResult[domain.Attachment]
	_ = json.Unmarshal([]byte(out), &attPage)
	if len(attPage.Items) != 3 {
		t.Fatalf("expected 3 preserved attachments after orphan, got %d", len(attPage.Items))
	}

	code, _, errOut = runner.run(t, "", true, "delete", mem.ID)
	if code != domain.ExitOK {
		t.Fatalf("memory delete failed (%d): %s", code, errOut)
	}
	if len(pb.attachments) != 0 {
		t.Fatalf("expected cascade delete to remove all attachments, remaining=%d", len(pb.attachments))
	}
}

func TestWriteOutputModesAndPrecedence(t *testing.T) {
	pb := newMockPB(t)
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	repoDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(repoDir, "one.txt")
	f2 := filepath.Join(repoDir, "two.txt")
	f3 := filepath.Join(repoDir, "three.txt")
	for _, p := range []string{f1, f2, f3} {
		if err := os.WriteFile(p, []byte("file payload"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runner := &cliRunner{
		cfgPath: cfgPath,
		workDir: repoDir,
		env:     map[string]string{},
		now:     pb.now,
	}

	// Setup and login.
	if code, _, errOut := runner.run(t, "adminpass\n", false,
		"setup", "--url", pb.server.URL,
		"--email", "admin@example.com", "--password-stdin",
		"--create-user", "--user-email", "agent@example.com", "--user-password", "userpass123",
		"--save-url",
	); code != domain.ExitOK {
		t.Fatalf("setup failed (%d): %s", code, errOut)
	}
	if code, _, errOut := runner.run(t, "userpass123\n", false, "auth", "login", "--email", "agent@example.com", "--password-stdin"); code != domain.ExitOK {
		t.Fatalf("login failed (%d): %s", code, errOut)
	}

	// 1. Default compact mode across all 6 write commands.
	code, out, errOut := runner.run(t, "", true, "project", "create", "alpha", "--name", "Alpha", "--description", "Alpha description")
	if code != domain.ExitOK || out != "created project \"alpha\"\n" {
		t.Fatalf("project create compact = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "project", "update", "alpha", "--description", "Alpha v2")
	if code != domain.ExitOK || out != "updated project \"alpha\"\n" {
		t.Fatalf("project update compact = (%d) %q / %s", code, out, errOut)
	}
	if code, _, errOut := runner.run(t, "", true, "init", "alpha"); code != domain.ExitOK {
		t.Fatalf("init failed (%d): %s", code, errOut)
	}

	code, out, errOut = runner.run(t, "", true, "add", "--title", "Compact Mem", "--content", "very verbose body text")
	if code != domain.ExitOK || !strings.HasPrefix(out, "saved memory mem_") || !strings.HasSuffix(out, "\n") || strings.Contains(out, "very verbose body text") {
		t.Fatalf("add compact = (%d) %q / %s", code, out, errOut)
	}
	memID := strings.TrimPrefix(strings.TrimSpace(out), "saved memory ")

	code, out, errOut = runner.run(t, "", true, "add", "--title", "Compact Mem Att", "--content", "hidden body", "--attach", f1)
	if code != domain.ExitOK || !strings.HasPrefix(out, "saved memory mem_") || !strings.HasSuffix(out, " (1 file)\n") || strings.Contains(out, "hidden body") {
		t.Fatalf("add --attach compact = (%d) %q / %s", code, out, errOut)
	}

	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Compact Mem Updated")
	if code != domain.ExitOK || out != fmt.Sprintf("updated memory %s\n", memID) {
		t.Fatalf("update compact = (%d) %q / %s", code, out, errOut)
	}

	code, out, errOut = runner.run(t, "", true, "attachment", "add", memID, f1)
	if code != domain.ExitOK || !strings.HasPrefix(out, "saved attachment att_") || !strings.HasSuffix(out, "\n") || strings.Contains(out, "one.txt") {
		t.Fatalf("attachment add (1) compact = (%d) %q / %s", code, out, errOut)
	}
	att1ID := strings.TrimPrefix(strings.TrimSpace(out), "saved attachment ")

	code, out, errOut = runner.run(t, "", true, "attachment", "add", memID, f2, f3)
	if code != domain.ExitOK || !strings.HasPrefix(out, "saved 2 attachments (") || !strings.HasSuffix(out, ")\n") || strings.Contains(out, "two.txt") {
		t.Fatalf("attachment add (2) compact = (%d) %q / %s", code, out, errOut)
	}

	code, out, errOut = runner.run(t, "", true, "attachment", "update", att1ID, "--description", "short note")
	if code != domain.ExitOK || out != fmt.Sprintf("updated attachment %s\n", att1ID) {
		t.Fatalf("attachment update compact = (%d) %q / %s", code, out, errOut)
	}

	// 2. Explicit --full restores full text output for all 6 write commands.
	code, out, errOut = runner.run(t, "", true, "project", "create", "beta", "--description", "Beta desc", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# beta") || !strings.Contains(out, "Beta desc") {
		t.Fatalf("project create --full = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "project", "update", "beta", "--description", "Beta v2", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# beta") || !strings.Contains(out, "Beta v2") {
		t.Fatalf("project update --full = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "add", "--title", "Full Mem", "--content", "shown body text", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# Full Mem") || !strings.Contains(out, "shown body text") {
		t.Fatalf("add --full = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Full Updated", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# Full Updated") || !strings.Contains(out, "very verbose body text") {
		t.Fatalf("update --full = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "attachment", "add", memID, f1, "--name", "one-full.txt", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# one-full.txt") {
		t.Fatalf("attachment add --full = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "attachment", "update", att1ID, "--description", "full note", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# one.txt") || !strings.Contains(out, "full note") {
		t.Fatalf("attachment update --full = (%d) %q / %s", code, out, errOut)
	}

	// 3. config.yaml write_output: full makes writes full by default and survives auth login.
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, append(rawCfg, []byte("write_output: full\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runner.run(t, "userpass123\n", false, "auth", "login", "--email", "agent@example.com", "--password-stdin"); code != domain.ExitOK {
		t.Fatalf("re-login failed (%d): %s", code, errOut)
	}
	afterLoginCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(afterLoginCfg), "write_output: full") {
		t.Fatalf("auth login wiped write_output from config.yaml:\n%s", string(afterLoginCfg))
	}

	code, out, errOut = runner.run(t, "", true, "add", "--title", "Config Full", "--content", "body from config full")
	if code != domain.ExitOK || !strings.Contains(out, "# Config Full") || !strings.Contains(out, "body from config full") {
		t.Fatalf("config write_output: full add = (%d) %q / %s", code, out, errOut)
	}

	// --full=false overrides config.yaml write_output: full.
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Override Compact", "--full=false")
	if code != domain.ExitOK || out != fmt.Sprintf("updated memory %s\n", memID) {
		t.Fatalf("--full=false override = (%d) %q / %s", code, out, errOut)
	}

	// MIA_WRITE_OUTPUT=compact overrides config.yaml write_output: full.
	runner.env["MIA_WRITE_OUTPUT"] = "compact"
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Env Compact")
	if code != domain.ExitOK || out != fmt.Sprintf("updated memory %s\n", memID) {
		t.Fatalf("MIA_WRITE_OUTPUT=compact override = (%d) %q / %s", code, out, errOut)
	}
	// --full overrides MIA_WRITE_OUTPUT=compact.
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Flag Full", "--full")
	if code != domain.ExitOK || !strings.Contains(out, "# Flag Full") {
		t.Fatalf("--full override env compact = (%d) %q / %s", code, out, errOut)
	}

	// MIA_WRITE_OUTPUT=full overrides default/compact config, and --full=false overrides it.
	if err := os.WriteFile(cfgPath, []byte(strings.ReplaceAll(string(afterLoginCfg), "write_output: full", "write_output: compact")), 0o600); err != nil {
		t.Fatal(err)
	}
	runner.env["MIA_WRITE_OUTPUT"] = "full"
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Env Full")
	if code != domain.ExitOK || !strings.Contains(out, "# Env Full") {
		t.Fatalf("MIA_WRITE_OUTPUT=full override = (%d) %q / %s", code, out, errOut)
	}
	code, out, errOut = runner.run(t, "", true, "update", memID, "--title", "Flag False Over Env", "--full=false")
	if code != domain.ExitOK || out != fmt.Sprintf("updated memory %s\n", memID) {
		t.Fatalf("--full=false override env full = (%d) %q / %s", code, out, errOut)
	}

	// 4. --json always returns full JSON record even in compact mode / with --full=false.
	runner.env["MIA_WRITE_OUTPUT"] = "compact"
	code, out, errOut = runner.run(t, "", true, "--json", "add", "--title", "JSON Full", "--content", "json body always present", "--full=false")
	if code != domain.ExitOK {
		t.Fatalf("add --json --full=false failed (%d): %s", code, errOut)
	}
	var jsonMem domain.Memory
	if err := json.Unmarshal([]byte(out), &jsonMem); err != nil || jsonMem.ContentValue() != "json body always present" {
		t.Fatalf("expected full JSON memory even with --full=false, err=%v out=%s", err, out)
	}

	code, out, errOut = runner.run(t, "", true, "--json", "attachment", "add", memID, f1, "--name", "single-json.txt", "--full=false")
	if code != domain.ExitOK {
		t.Fatalf("attachment add (1) --json failed (%d): %s", code, errOut)
	}
	var singleAtt domain.Attachment
	if err := json.Unmarshal([]byte(out), &singleAtt); err != nil || singleAtt.Filename != "single-json.txt" {
		t.Fatalf("expected single attachment JSON object, err=%v out=%s", err, out)
	}

	code, out, errOut = runner.run(t, "", true, "--json", "attachment", "add", memID, f2, f3, "--replace", "--full=false")
	if code != domain.ExitOK {
		t.Fatalf("attachment add (2) --json failed (%d): %s", code, errOut)
	}
	var multiAtts []domain.Attachment
	if err := json.Unmarshal([]byte(out), &multiAtts); err != nil || len(multiAtts) != 2 {
		t.Fatalf("expected attachment JSON array, err=%v out=%s", err, out)
	}

	// 5. Invalid MIA_WRITE_OUTPUT and invalid config.yaml write_output return ExitUsage.
	runner.env["MIA_WRITE_OUTPUT"] = "invalid"
	if code, _, _ := runner.run(t, "", true, "project", "update", "alpha", "--name", "X"); code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for invalid MIA_WRITE_OUTPUT, got %d", code)
	}
	delete(runner.env, "MIA_WRITE_OUTPUT")
	if err := os.WriteFile(cfgPath, []byte(strings.ReplaceAll(string(afterLoginCfg), "write_output: full", "write_output: invalid")), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runner.run(t, "", true, "project", "update", "alpha", "--name", "X"); code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for invalid config write_output, got %d", code)
	}
}

func TestConfigGetCommand(t *testing.T) {
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	envCfg := filepath.Join(tmp, "env-config.yaml")
	flagCfg := filepath.Join(tmp, "flag-config.yaml")

	run := func(env map[string]string, args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		app := NewApp(
			WithIO(strings.NewReader(""), &out, &errBuf),
			WithIsStdinTTY(func() bool { return true }),
			WithGetwd(func() (string, error) { return tmp, nil }),
			WithEnv(func(k string) (string, bool) {
				v, ok := env[k]
				return v, ok
			}),
			WithHomeDir(func() (string, error) { return homeDir, nil }),
		)
		code := Execute(context.Background(), app, args)
		return code, out.String(), errBuf.String()
	}

	// Default path when no env/flag is set and file does not exist.
	wantHome := filepath.Join(homeDir, ".config", "mia", "config.yaml")
	if code, out, errOut := run(map[string]string{}, "config", "get"); code != domain.ExitOK || out != wantHome+"\n" {
		t.Fatalf("default config get = (%d) %q / %s; want %q", code, out, errOut, wantHome+"\n")
	}

	// XDG_CONFIG_HOME override.
	wantXDG := filepath.Join(xdgDir, "mia", "config.yaml")
	if code, out, errOut := run(map[string]string{"XDG_CONFIG_HOME": xdgDir}, "config", "get"); code != domain.ExitOK || out != wantXDG+"\n" {
		t.Fatalf("XDG config get = (%d) %q / %s; want %q", code, out, errOut, wantXDG+"\n")
	}

	// MIA_CONFIG overrides XDG_CONFIG_HOME.
	envWithBoth := map[string]string{"XDG_CONFIG_HOME": xdgDir, "MIA_CONFIG": envCfg}
	if code, out, errOut := run(envWithBoth, "config", "get"); code != domain.ExitOK || out != envCfg+"\n" {
		t.Fatalf("MIA_CONFIG config get = (%d) %q / %s; want %q", code, out, errOut, envCfg+"\n")
	}

	// --config overrides MIA_CONFIG.
	if code, out, errOut := run(envWithBoth, "--config", flagCfg, "config", "get"); code != domain.ExitOK || out != flagCfg+"\n" {
		t.Fatalf("--config config get = (%d) %q / %s; want %q", code, out, errOut, flagCfg+"\n")
	}

	// --json emits {"config_path": "<path>"}.
	code, out, errOut := run(envWithBoth, "--json", "--config", flagCfg, "config", "get")
	if code != domain.ExitOK {
		t.Fatalf("config get --json failed (%d): %s", code, errOut)
	}
	var parsed struct {
		ConfigPath string `json:"config_path"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil || parsed.ConfigPath != flagCfg {
		t.Fatalf("config get --json = %q (err=%v), want config_path=%q", out, err, flagCfg)
	}

	// Corrupted YAML still prints the path without failing.
	if err := os.WriteFile(flagCfg, []byte(":::invalid: [yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(map[string]string{}, "--config", flagCfg, "config", "get"); code != domain.ExitOK || out != flagCfg+"\n" {
		t.Fatalf("corrupted YAML config get = (%d) %q / %s; want %q", code, out, errOut, flagCfg+"\n")
	}

	// Extra positional arg fails with ExitUsage (2).
	if code, _, _ := run(map[string]string{}, "config", "get", "extra"); code != domain.ExitUsage {
		t.Fatalf("expected ExitUsage for extra arg on config get, got %d", code)
	}
}
