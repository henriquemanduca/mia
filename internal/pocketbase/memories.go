package pocketbase

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	memoriesRecordsPath  = "/api/collections/memories/records"
	memoryExpand         = "project,attachments_via_memory"
	memoryMetadataFields = "id,project,title,tags,created,updated,expand.project.slug,expand.project.name,expand.attachments_via_memory.id"
	getMemoriesChunkSize = 50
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
		Attachments []pbAttachmentRecord `json:"attachments_via_memory"`
	} `json:"expand"`
}

func (r pbMemoryRecord) toDomain(includeContent, includeAttachments bool) domain.Memory {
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
	var attachments []domain.Attachment
	if includeAttachments && len(r.Expand.Attachments) > 0 {
		attachments = make([]domain.Attachment, 0, len(r.Expand.Attachments))
		for _, a := range r.Expand.Attachments {
			attachments = append(attachments, a.toDomain())
		}
	}
	return domain.Memory{
		ID:              r.ID,
		ProjectID:       r.Project,
		ProjectSlug:     slug,
		Title:           r.Title,
		Content:         content,
		Tags:            tags,
		AttachmentCount: len(r.Expand.Attachments),
		Attachments:     attachments,
		Created:         NormalizeTimestamp(r.Created),
		Updated:         NormalizeTimestamp(r.Updated),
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
	return rec.toDomain(true, false), nil
}

// GetMemory fetches a single memory record including its full content and attachment metadata.
func (c *Client) GetMemory(ctx context.Context, id string) (domain.Memory, error) {
	q := url.Values{}
	q.Set("expand", memoryExpand)

	var rec pbMemoryRecord
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodGet, path, q, nil, &rec, authModeUser, ""); err != nil {
		return domain.Memory{}, err
	}
	return rec.toDomain(true, true), nil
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
	q.Set("expand", memoryExpand)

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
		items = append(items, r.toDomain(opts.IncludeContent, opts.IncludeContent))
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
	q.Set("expand", memoryExpand)

	var rec pbMemoryRecord
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodPatch, path, q, body, &rec, authModeUser, ""); err != nil {
		return domain.Memory{}, err
	}
	return rec.toDomain(true, true), nil
}

// DeleteMemory permanently deletes a memory record by ID.
func (c *Client) DeleteMemory(ctx context.Context, id string) error {
	path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil, authModeUser, "")
}

// GetMemories fetches multiple memory records including their full content,
// batching requests with filter/skipTotal=1 and preserving the caller's ID order.
func (c *Client) GetMemories(ctx context.Context, ids []string) ([]domain.Memory, error) {
	if len(ids) == 0 {
		return []domain.Memory{}, nil
	}
	if len(ids) == 1 {
		mem, err := c.GetMemory(ctx, ids[0])
		if err != nil {
			return nil, err
		}
		return []domain.Memory{mem}, nil
	}

	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	byID := make(map[string]domain.Memory, len(unique))
	for start := 0; start < len(unique); start += getMemoriesChunkSize {
		end := start + getMemoriesChunkSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]

		clauses := make([]string, 0, len(chunk))
		for _, id := range chunk {
			clauses = append(clauses, fmt.Sprintf("id = '%s'", EscapeFilterValue(id)))
		}
		q := url.Values{}
		q.Set("filter", strings.Join(clauses, " || "))
		q.Set("page", "1")
		q.Set("perPage", strconv.Itoa(len(chunk)))
		q.Set("skipTotal", "1")
		q.Set("expand", memoryExpand)

		var resp pbListResponse[pbMemoryRecord]
		if err := c.doJSON(ctx, http.MethodGet, memoriesRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
			return nil, err
		}
		for _, r := range resp.Items {
			byID[r.ID] = r.toDomain(true, true)
		}
	}

	out := make([]domain.Memory, 0, len(ids))
	for _, id := range ids {
		mem, ok := byID[id]
		if !ok {
			return nil, domain.NewNotFoundError(fmt.Sprintf("memory %q not found", id))
		}
		out = append(out, mem)
	}
	return out, nil
}

// DeleteMemories permanently deletes multiple memory records, using PocketBase's
// transactional /api/batch endpoint when enabled and falling back sequentially otherwise.
func (c *Client) DeleteMemories(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		return c.DeleteMemory(ctx, ids[0])
	}

	for start := 0; start < len(ids); start += batchChunkSize {
		end := start + batchChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		if len(chunk) > 1 && !c.batchDisabled.Load() {
			reqs := make([]pbBatchRequest, 0, len(chunk))
			for _, id := range chunk {
				reqs = append(reqs, pbBatchRequest{
					Method: http.MethodDelete,
					URL:    fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(id)),
				})
			}
			err := c.doBatch(ctx, reqs)
			if err == nil {
				continue
			}
			if !errors.Is(err, errBatchUnavailable) {
				return err
			}
		}

		for _, id := range chunk {
			if err := c.DeleteMemory(ctx, id); err != nil {
				return err
			}
		}
	}
	return nil
}
