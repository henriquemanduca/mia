package pocketbase

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

const authRule = "@request.auth.id != '' && @request.auth.collectionName = 'users'"

var sqlIndexNameRegex = regexp.MustCompile("(?i)CREATE\\s+(?:UNIQUE\\s+)?INDEX\\s+(?:IF\\s+NOT\\s+EXISTS\\s+)?[`\"']?([a-zA-Z0-9_]+)[`\"']?")

// SetupOptions configures PocketBase schema bootstrap and optional user creation.
type SetupOptions struct {
	SuperuserEmail    string
	SuperuserPassword string
	CreateUser        bool
	UserEmail         string
	UserPassword      string
	UserName          string
}

type pbCollection struct {
	ID         string    `json:"id,omitempty"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	System     bool      `json:"system"`
	ListRule   *string   `json:"listRule"`
	ViewRule   *string   `json:"viewRule"`
	CreateRule *string   `json:"createRule"`
	UpdateRule *string   `json:"updateRule"`
	DeleteRule *string   `json:"deleteRule"`
	Fields     []pbField `json:"fields"`
	Indexes    []string  `json:"indexes,omitempty"`
}

type pbField struct {
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	Required      bool     `json:"required,omitempty"`
	Min           *int     `json:"min,omitempty"`
	Max           int      `json:"max,omitempty"`
	MaxSize       int      `json:"maxSize,omitempty"`
	OnlyInt       *bool    `json:"onlyInt,omitempty"`
	Pattern       string   `json:"pattern,omitempty"`
	CollectionID  string   `json:"collectionId,omitempty"`
	MaxSelect     int      `json:"maxSelect,omitempty"`
	CascadeDelete *bool    `json:"cascadeDelete,omitempty"`
	MimeTypes     []string `json:"mimeTypes,omitempty"`
	Protected     *bool    `json:"protected,omitempty"`
	OnCreate      bool     `json:"onCreate,omitempty"`
	OnUpdate      bool     `json:"onUpdate,omitempty"`
}

func strPtr(s string) *string { return &s }

func boolPtr(b bool) *bool { return &b }

func intPtr(i int) *int { return &i }

// CanonicalCollections returns the PocketBase v0.23+ collection definitions used by mia.
func CanonicalCollections(projectsCollectionID string) []pbCollection {
	return CanonicalCollectionsWithIDs(projectsCollectionID, "pbc_miamemories")
}

// CanonicalCollectionsWithIDs returns the canonical collection definitions wired to the
// provided projects and memories collection IDs.
func CanonicalCollectionsWithIDs(projectsCollectionID, memoriesCollectionID string) []pbCollection {
	if projectsCollectionID == "" {
		projectsCollectionID = "pbc_miaprojects"
	}
	if memoriesCollectionID == "" {
		memoriesCollectionID = "pbc_miamemories"
	}
	return []pbCollection{
		{
			ID:         projectsCollectionID,
			Name:       "projects",
			Type:       "base",
			System:     false,
			ListRule:   strPtr(authRule),
			ViewRule:   strPtr(authRule),
			CreateRule: strPtr(authRule),
			UpdateRule: strPtr(authRule),
			DeleteRule: strPtr(authRule),
			Fields: []pbField{
				{Name: "slug", Type: "text", Required: true, Min: intPtr(1), Max: 64, Pattern: `^[a-z0-9]+(?:-[a-z0-9]+)*$`},
				{Name: "name", Type: "text", Max: 120},
				{Name: "description", Type: "text", Max: 1000},
				{Name: "created", Type: "autodate", OnCreate: true, OnUpdate: false},
				{Name: "updated", Type: "autodate", OnCreate: true, OnUpdate: true},
			},
			Indexes: []string{
				"CREATE UNIQUE INDEX idx_projects_slug ON projects (slug)",
			},
		},
		{
			ID:         memoriesCollectionID,
			Name:       "memories",
			Type:       "base",
			System:     false,
			ListRule:   strPtr(authRule),
			ViewRule:   strPtr(authRule),
			CreateRule: strPtr(authRule),
			UpdateRule: strPtr(authRule),
			DeleteRule: strPtr(authRule),
			Fields: []pbField{
				{Name: "project", Type: "relation", Required: false, CollectionID: projectsCollectionID, MaxSelect: 1, CascadeDelete: boolPtr(false)},
				{Name: "title", Type: "text", Required: true, Min: intPtr(1), Max: 255},
				{Name: "content", Type: "text", Required: true, Max: domain.MaxContentBytes},
				{Name: "tags", Type: "json", MaxSize: 65536},
				{Name: "created", Type: "autodate", OnCreate: true, OnUpdate: false},
				{Name: "updated", Type: "autodate", OnCreate: true, OnUpdate: true},
			},
			Indexes: []string{
				"CREATE INDEX idx_memories_project_updated ON memories (project, updated)",
				"CREATE INDEX idx_memories_updated ON memories (updated)",
			},
		},
		{
			ID:         "pbc_miaattachments",
			Name:       "attachments",
			Type:       "base",
			System:     false,
			ListRule:   strPtr(authRule),
			ViewRule:   strPtr(authRule),
			CreateRule: strPtr(authRule),
			UpdateRule: strPtr(authRule),
			DeleteRule: strPtr(authRule),
			Fields: []pbField{
				{Name: "memory", Type: "relation", Required: true, CollectionID: memoriesCollectionID, MaxSelect: 1, CascadeDelete: boolPtr(true)},
				{Name: "file", Type: "file", Required: true, MaxSelect: 1, MaxSize: domain.MaxAttachmentBytes, Protected: boolPtr(true)},
				{Name: "filename", Type: "text", Required: true, Min: intPtr(1), Max: domain.MaxFilenameRunes},
				{Name: "source_path", Type: "text", Max: domain.MaxSourcePathRunes},
				{Name: "description", Type: "text", Max: domain.MaxAttachmentDescriptionRunes},
				{Name: "size", Type: "number", Min: intPtr(0), OnlyInt: boolPtr(true)},
				{Name: "mime_type", Type: "text", Max: 255},
				{Name: "created", Type: "autodate", OnCreate: true, OnUpdate: false},
				{Name: "updated", Type: "autodate", OnCreate: true, OnUpdate: true},
			},
			Indexes: []string{
				"CREATE UNIQUE INDEX idx_attachments_memory_filename ON attachments (memory, filename)",
				"CREATE INDEX idx_attachments_memory_created ON attachments (memory, created)",
			},
		},
	}
}

// Setup authenticates as a PocketBase superuser (ephemerally, never persisted),
// ensures required collections exist and match the canonical schema idempotently,
// and optionally creates a regular user account.
func (c *Client) Setup(ctx context.Context, opts SetupOptions) (domain.SetupReport, error) {
	if strings.TrimSpace(opts.SuperuserEmail) == "" || opts.SuperuserPassword == "" {
		return domain.SetupReport{}, domain.NewUsageError("superuser email and password are required for setup")
	}
	if opts.CreateUser {
		if strings.TrimSpace(opts.UserEmail) == "" || opts.UserPassword == "" {
			return domain.SetupReport{}, domain.NewUsageError("--user-email and --user-password are required when --create-user is set")
		}
	}

	suSession, err := c.AuthWithPassword(ctx, "_superusers", opts.SuperuserEmail, opts.SuperuserPassword)
	if err != nil {
		return domain.SetupReport{}, err
	}
	suToken := suSession.Token

	report := domain.SetupReport{
		URL: c.baseURL,
	}

	// 1. Verify users collection exists.
	usersCol, err := c.getCollectionRaw(ctx, "users", suToken)
	if err != nil {
		return report, fmt.Errorf("verify users collection: %w", err)
	}
	report.Collections = append(report.Collections, domain.CollectionStatus{
		Name:   mapString(usersCol, "name"),
		ID:     mapString(usersCol, "id"),
		Status: "verified",
	})

	// 2. Ensure projects collection exists and is up to date.
	projectsDef := CanonicalCollectionsWithIDs("pbc_miaprojects", "pbc_miamemories")[0]
	projectsCol, err := c.ensureCollection(ctx, projectsDef, suToken)
	if err != nil {
		return report, err
	}
	report.Collections = append(report.Collections, projectsCol.status)

	// 3. Ensure memories collection exists linked to actual projects collection ID.
	memoriesDef := CanonicalCollectionsWithIDs(projectsCol.id, "pbc_miamemories")[1]
	memoriesCol, err := c.ensureCollection(ctx, memoriesDef, suToken)
	if err != nil {
		return report, err
	}
	report.Collections = append(report.Collections, memoriesCol.status)

	// 4. Ensure attachments collection exists linked to actual memories collection ID.
	attachmentsDef := CanonicalCollectionsWithIDs(projectsCol.id, memoriesCol.id)[2]
	attachmentsCol, err := c.ensureCollection(ctx, attachmentsDef, suToken)
	if err != nil {
		return report, err
	}
	report.Collections = append(report.Collections, attachmentsCol.status)

	// 5. Optionally create a regular user in the users collection.
	if opts.CreateUser {
		body := map[string]any{
			"email":           strings.TrimSpace(opts.UserEmail),
			"password":        opts.UserPassword,
			"passwordConfirm": opts.UserPassword,
			"verified":        true,
		}
		if strings.TrimSpace(opts.UserName) != "" {
			body["name"] = strings.TrimSpace(opts.UserName)
		}
		var created struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		}
		if err := c.doJSON(ctx, http.MethodPost, "/api/collections/users/records", nil, body, &created, authModeExplicitToken, suToken); err != nil {
			return report, err
		}
		report.UserCreated = true
		report.UserEmail = created.Email
		report.UserID = created.ID
	}

	return report, nil
}

type ensuredCollection struct {
	id     string
	status domain.CollectionStatus
}

func (c *Client) getCollectionRaw(ctx context.Context, name, suToken string) (map[string]any, error) {
	var col map[string]any
	path := fmt.Sprintf("/api/collections/%s", url.PathEscape(name))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &col, authModeExplicitToken, suToken); err != nil {
		return nil, err
	}
	return col, nil
}

func (c *Client) ensureCollection(ctx context.Context, def pbCollection, suToken string) (ensuredCollection, error) {
	existing, err := c.getCollectionRaw(ctx, def.Name, suToken)
	if err == nil {
		existingID := mapString(existing, "id")
		existingName := mapString(existing, "name")
		if existingName == "" {
			existingName = def.Name
		}

		merged, changed, err := mergeCollectionSchema(existing, def)
		if err != nil {
			return ensuredCollection{}, err
		}
		if !changed {
			return ensuredCollection{
				id: existingID,
				status: domain.CollectionStatus{
					Name:   existingName,
					ID:     existingID,
					Status: "exists",
				},
			}, nil
		}

		target := existingID
		if target == "" {
			target = existingName
		}
		path := fmt.Sprintf("/api/collections/%s", url.PathEscape(target))
		var updated map[string]any
		if err := c.doJSON(ctx, http.MethodPatch, path, nil, merged, &updated, authModeExplicitToken, suToken); err != nil {
			return ensuredCollection{}, err
		}
		updatedID := mapString(updated, "id")
		if updatedID == "" {
			updatedID = existingID
		}
		updatedName := mapString(updated, "name")
		if updatedName == "" {
			updatedName = existingName
		}
		return ensuredCollection{
			id: updatedID,
			status: domain.CollectionStatus{
				Name:   updatedName,
				ID:     updatedID,
				Status: "updated",
			},
		}, nil
	}
	if domain.ExitCodeOf(err) != domain.ExitNotFound {
		return ensuredCollection{}, err
	}

	var created map[string]any
	if err := c.doJSON(ctx, http.MethodPost, "/api/collections", nil, def, &created, authModeExplicitToken, suToken); err != nil {
		return ensuredCollection{}, err
	}
	createdID := mapString(created, "id")
	createdName := mapString(created, "name")
	if createdName == "" {
		createdName = def.Name
	}
	return ensuredCollection{
		id: createdID,
		status: domain.CollectionStatus{
			Name:   createdName,
			ID:     createdID,
			Status: "created",
		},
	}, nil
}

// mergeCollectionSchema reconciles an existing raw PocketBase collection JSON object
// with a canonical pbCollection definition without dropping system fields (such as id),
// PocketBase-assigned field IDs, custom fields, or already-present indexes.
func mergeCollectionSchema(existing map[string]any, def pbCollection) (map[string]any, bool, error) {
	rawCopy, err := json.Marshal(existing)
	if err != nil {
		return nil, false, fmt.Errorf("clone collection %s: %w", def.Name, err)
	}
	var merged map[string]any
	if err := json.Unmarshal(rawCopy, &merged); err != nil {
		return nil, false, fmt.Errorf("decode collection %s clone: %w", def.Name, err)
	}

	changed := false

	// 1. Reconcile collection rules.
	rules := map[string]*string{
		"listRule":   def.ListRule,
		"viewRule":   def.ViewRule,
		"createRule": def.CreateRule,
		"updateRule": def.UpdateRule,
		"deleteRule": def.DeleteRule,
	}
	for key, wantPtr := range rules {
		if wantPtr == nil {
			continue
		}
		want := *wantPtr
		cur, exists := merged[key]
		curStr, isStr := cur.(string)
		if !exists || !isStr || curStr != want {
			merged[key] = want
			changed = true
		}
	}

	// 2. Reconcile fields by name while preserving existing system/custom fields and IDs.
	var fields []any
	if rawFields, ok := merged["fields"].([]any); ok {
		fields = rawFields
	} else {
		fields = []any{}
	}

	byName := make(map[string]map[string]any, len(fields))
	for _, entry := range fields {
		if fm, ok := entry.(map[string]any); ok {
			if n := mapString(fm, "name"); n != "" {
				byName[n] = fm
			}
		}
	}

	for _, cf := range def.Fields {
		wantMap, err := structToMap(cf)
		if err != nil {
			return nil, false, fmt.Errorf("encode canonical field %s.%s: %w", def.Name, cf.Name, err)
		}
		existingField, ok := byName[cf.Name]
		if !ok {
			fields = append(fields, wantMap)
			byName[cf.Name] = wantMap
			changed = true
			continue
		}
		for k, wantVal := range wantMap {
			if curVal, has := existingField[k]; !has || !reflect.DeepEqual(curVal, wantVal) {
				existingField[k] = wantVal
				changed = true
			}
		}
	}
	merged["fields"] = fields

	// 3. Reconcile indexes by extracted SQL index name (handles backticks/quotes/case).
	var indexes []any
	if rawIdx, ok := merged["indexes"].([]any); ok {
		indexes = rawIdx
	} else {
		indexes = []any{}
	}

	existingIndexNames := make(map[string]struct{}, len(indexes))
	for _, entry := range indexes {
		if s, ok := entry.(string); ok {
			if name := extractSQLIndexName(s); name != "" {
				existingIndexNames[name] = struct{}{}
			}
		}
	}

	for _, wantIdx := range def.Indexes {
		idxName := extractSQLIndexName(wantIdx)
		if idxName != "" {
			if _, exists := existingIndexNames[idxName]; exists {
				continue
			}
			existingIndexNames[idxName] = struct{}{}
		}
		indexes = append(indexes, wantIdx)
		changed = true
	}
	merged["indexes"] = indexes

	return merged, changed, nil
}

func extractSQLIndexName(stmt string) string {
	m := sqlIndexNameRegex.FindStringSubmatch(stmt)
	if len(m) < 2 {
		return ""
	}
	return strings.ToLower(m[1])
}

func structToMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}
