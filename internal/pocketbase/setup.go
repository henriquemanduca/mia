package pocketbase

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/henrique/mia/internal/domain"
)

const authRule = "@request.auth.id != '' && @request.auth.collectionName = 'users'"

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
	Name          string `json:"name"`
	Type          string `json:"type"`
	Required      bool   `json:"required,omitempty"`
	Min           int    `json:"min,omitempty"`
	Max           int    `json:"max,omitempty"`
	MaxSize       int    `json:"maxSize,omitempty"`
	Pattern       string `json:"pattern,omitempty"`
	CollectionID  string `json:"collectionId,omitempty"`
	MaxSelect     int    `json:"maxSelect,omitempty"`
	CascadeDelete *bool  `json:"cascadeDelete,omitempty"`
	OnCreate      bool   `json:"onCreate,omitempty"`
	OnUpdate      bool   `json:"onUpdate,omitempty"`
}

func strPtr(s string) *string { return &s }

func boolPtr(b bool) *bool { return &b }

// CanonicalCollections returns the PocketBase v0.23+ collection definitions used by mia.
func CanonicalCollections(projectsCollectionID string) []pbCollection {
	if projectsCollectionID == "" {
		projectsCollectionID = "pbc_miaprojects"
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
				{Name: "slug", Type: "text", Required: true, Min: 1, Max: 64, Pattern: `^[a-z0-9]+(?:-[a-z0-9]+)*$`},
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
			ID:         "pbc_miamemories",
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
				{Name: "title", Type: "text", Required: true, Min: 1, Max: 255},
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
	}
}

// Setup authenticates as a PocketBase superuser (ephemerally, never persisted),
// ensures required collections exist, and optionally creates a regular user account.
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
	usersCol, err := c.getCollection(ctx, "users", suToken)
	if err != nil {
		return report, fmt.Errorf("verify users collection: %w", err)
	}
	report.Collections = append(report.Collections, domain.CollectionStatus{
		Name:   usersCol.Name,
		ID:     usersCol.ID,
		Status: "verified",
	})

	// 2. Ensure projects collection exists.
	defs := CanonicalCollections("pbc_miaprojects")
	projectsDef := defs[0]
	projectsCol, err := c.ensureCollection(ctx, projectsDef, suToken)
	if err != nil {
		return report, err
	}
	report.Collections = append(report.Collections, projectsCol.status)

	// 3. Ensure memories collection exists linked to actual projects collection ID.
	memoriesDef := CanonicalCollections(projectsCol.col.ID)[1]
	memoriesCol, err := c.ensureCollection(ctx, memoriesDef, suToken)
	if err != nil {
		return report, err
	}
	report.Collections = append(report.Collections, memoriesCol.status)

	// 4. Optionally create a regular user in the users collection.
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
	col    pbCollection
	status domain.CollectionStatus
}

func (c *Client) getCollection(ctx context.Context, name, suToken string) (pbCollection, error) {
	var col pbCollection
	path := fmt.Sprintf("/api/collections/%s", name)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &col, authModeExplicitToken, suToken); err != nil {
		return pbCollection{}, err
	}
	return col, nil
}

func (c *Client) ensureCollection(ctx context.Context, def pbCollection, suToken string) (ensuredCollection, error) {
	existing, err := c.getCollection(ctx, def.Name, suToken)
	if err == nil {
		return ensuredCollection{
			col: existing,
			status: domain.CollectionStatus{
				Name:   existing.Name,
				ID:     existing.ID,
				Status: "exists",
			},
		}, nil
	}
	if domain.ExitCodeOf(err) != domain.ExitNotFound {
		return ensuredCollection{}, err
	}

	var created pbCollection
	if err := c.doJSON(ctx, http.MethodPost, "/api/collections", nil, def, &created, authModeExplicitToken, suToken); err != nil {
		return ensuredCollection{}, err
	}
	return ensuredCollection{
		col: created,
		status: domain.CollectionStatus{
			Name:   created.Name,
			ID:     created.ID,
			Status: "created",
		},
	}, nil
}
