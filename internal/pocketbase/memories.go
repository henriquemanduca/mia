package pocketbase

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/henrique/mia/internal/domain"
)

const (
	memoriesRecordsPath  = "/api/collections/memories/records"
	memoryMetadataFields = "id,project,title,tags,created,updated,expand.project.slug,expand.project.name"
)

type pbMemoryRecord struct {
	ID      string   `json:"id"`
	Project string   `json:"project"`
	Title   string   `json:"title"`
	Content *string  `json:"content"`
	Tags    []string `json:"tags"`
	Created string   `json:"created"`
	Updated string   `json:"updated"`
	Expand  struct {
		Project *struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"project"`
	} `json:"expand"`
}

func (r pbMemoryRecord) toDomain(includeContent bool) domain.Memory {
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	var content *string
	if includeContent {
		if r.Content != nil {
			v := *r.Content
			content = &v
		} else {
			empty := ""
			content = &empty
		}
	}
	slug := ""
	if r.Expand.Project != nil {
		slug = r.Expand.Project.Slug
	}
	return domain.Memory{
		ID:          r.ID,
		ProjectID:   r.Project,
		ProjectSlug: slug,
		Title:       r.Title,
		Content:     content,
		Tags:        tags,
		Created:     NormalizeTimestamp(r.Created),
		Updated:     NormalizeTimestamp(r.Updated),
	}
}

// CreateMemoryInput holds validated parameters for creating a memory record.
type CreateMemoryInput struct {
	ProjectID string // empty for global memory
	Title     string
	Content   string
	Tags      []string
}

// ListMemoriesOptions configures listing and searching memories.
type ListMemoriesOptions struct {
	Scope          domain.Scope
	Tags           []string
	Query          string
	Page           int
	PerPage        int
	Sort           string
	IncludeContent bool
}

// MemoryPatch specifies partial updates for a memory record.
// ProjectID == nil leaves project untouched; ProjectID pointing to "" moves the memory to global.
type MemoryPatch struct {
	ProjectID *string
	Title     *string
	Content   *string
	Tags      *[]string
}

// CreateMemory creates a new memory record in PocketBase.
func (c *Client) CreateMemory(ctx context.Context, input CreateMemoryInput) (domain.Memory, error) {
	if err := domain.ValidateTitle(input.Title); err != nil {
		return domain.Memory{}, err
	}
	if err := domain.ValidateContent(input.Content); err != nil {
		return domain.Memory{}, err
	}
	tags := input.Tags
	if tags == nil {
		tags = []string{}
	}

	body := map[string]any{
		"project": input.ProjectID,
		"title":   input.Title,
		"content": input.Content,
		"tags":    tags,
	}
	q := url.Values{}
	q.Set("expand", "project")

	var rec pbMemoryRecord
	if err := c.doJSON(ctx, http.MethodPost, memoriesRecordsPath, q, body, &rec, authModeUser, ""); err != nil {
		return domain.Memory{}, err
	}
	return rec.toDomain(true), nil
}

// GetMemory fetches a single memory record including its full content.
func (c *Client) GetMemory(ctx context.Context, id string) (domain.Memory, error) {
	q := url.Values{}
	q.Set("expand", "project")

	var rec pbMemoryRecord
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &rec, authModeUser, ""); err != nil {
		return domain.Memory{}, err
	}
	return rec.toDomain(true), nil
}

// ListMemories lists or searches memories using progressive disclosure by default.
func (c *Client) ListMemories(ctx context.Context, opts ListMemoriesOptions) (domain.PageResult[domain.Memory], error) {
	projectID := ""
	switch opts.Scope.Kind {
	case domain.ScopeProject, domain.ScopeProjectAndGlobal:
		proj, err := c.GetProjectBySlug(ctx, opts.Scope.ProjectSlug)
		if err != nil {
			return domain.PageResult[domain.Memory]{}, err
		}
		projectID = proj.ID
	case domain.ScopeGlobal, domain.ScopeAll:
		// No project lookup needed.
	default:
		return domain.PageResult[domain.Memory]{}, domain.NewUsageError("invalid read scope")
	}

	page := opts.Page
	if page <= 0 {
		page = 1
	}
	perPage := opts.PerPage
	if perPage <= 0 {
		perPage = 20
	}
	sortExpr := opts.Sort
	if sortExpr == "" {
		sortExpr = "-updated"
	}

	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("perPage", strconv.Itoa(perPage))
	q.Set("sort", sortExpr)
	q.Set("expand", "project")

	if filter := BuildMemoryFilter(projectID, opts.Scope.Kind, opts.Tags, opts.Query); filter != "" {
		q.Set("filter", filter)
	}
	if !opts.IncludeContent {
		q.Set("fields", memoryMetadataFields)
	}

	var resp pbListResponse[pbMemoryRecord]
	if err := c.doJSON(ctx, http.MethodGet, memoriesRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return domain.PageResult[domain.Memory]{}, err
	}

	items := make([]domain.Memory, 0, len(resp.Items))
	for _, r := range resp.Items {
		items = append(items, r.toDomain(opts.IncludeContent))
	}
	return domain.PageResult[domain.Memory]{
		Items:      items,
		Page:       resp.Page,
		PerPage:    resp.PerPage,
		TotalItems: resp.TotalItems,
		TotalPages: resp.TotalPages,
	}, nil
}

// UpdateMemory applies a partial update to an existing memory record.
func (c *Client) UpdateMemory(ctx context.Context, id string, patch MemoryPatch) (domain.Memory, error) {
	body := map[string]any{}
	if patch.ProjectID != nil {
		body["project"] = *patch.ProjectID
	}
	if patch.Title != nil {
		if err := domain.ValidateTitle(*patch.Title); err != nil {
			return domain.Memory{}, err
		}
		body["title"] = *patch.Title
	}
	if patch.Content != nil {
		if err := domain.ValidateContent(*patch.Content); err != nil {
			return domain.Memory{}, err
		}
		body["content"] = *patch.Content
	}
	if patch.Tags != nil {
		tags := *patch.Tags
		if tags == nil {
			tags = []string{}
		}
		body["tags"] = tags
	}
	if len(body) == 0 {
		return domain.Memory{}, domain.NewUsageError("no memory fields specified to update")
	}

	q := url.Values{}
	q.Set("expand", "project")

	var rec pbMemoryRecord
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodPatch, path, q, body, &rec, authModeUser, ""); err != nil {
		return domain.Memory{}, err
	}
	return rec.toDomain(true), nil
}

// DeleteMemory permanently deletes a memory record by ID.
func (c *Client) DeleteMemory(ctx context.Context, id string) error {
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil, authModeUser, "")
}
