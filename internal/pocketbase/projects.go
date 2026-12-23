package pocketbase

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	projectsRecordsPath = "/api/collections/projects/records"
	maxLoopIterations   = 1000
	batchPerPage        = 500
)

type pbListResponse[T any] struct {
	Page       int `json:"page"`
	PerPage    int `json:"perPage"`
	TotalItems int `json:"totalItems"`
	TotalPages int `json:"totalPages"`
	Items      []T `json:"items"`
}

type pbProjectRecord struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Created     string `json:"created"`
	Updated     string `json:"updated"`
}

func (r pbProjectRecord) toDomain() domain.Project {
	return domain.Project{
		ID:          r.ID,
		Slug:        r.Slug,
		Name:        r.Name,
		Description: r.Description,
		Created:     NormalizeTimestamp(r.Created),
		Updated:     NormalizeTimestamp(r.Updated),
	}
}

// ProjectPatch specifies partial updates for a project record.
type ProjectPatch struct {
	Name        *string
	Description *string
}

// CreateProject creates a new project record in PocketBase.
func (c *Client) CreateProject(ctx context.Context, slug, name, description string) (domain.Project, error) {
	if err := domain.ValidateSlug(slug); err != nil {
		return domain.Project{}, err
	}
	if err := domain.ValidateProjectName(name); err != nil {
		return domain.Project{}, err
	}
	if err := domain.ValidateProjectDescription(description); err != nil {
		return domain.Project{}, err
	}

	body := map[string]any{
		"slug":        slug,
		"name":        name,
		"description": description,
	}
	var rec pbProjectRecord
	if err := c.doJSON(ctx, http.MethodPost, projectsRecordsPath, nil, body, &rec, authModeUser, ""); err != nil {
		return domain.Project{}, err
	}
	return rec.toDomain(), nil
}

// ListProjects fetches a page of project records.
func (c *Client) ListProjects(ctx context.Context, page, perPage int, sortExpr string) (domain.PageResult[domain.Project], error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}
	if sortExpr == "" {
		sortExpr = "slug"
	}

	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("perPage", strconv.Itoa(perPage))
	q.Set("sort", sortExpr)

	var resp pbListResponse[pbProjectRecord]
	if err := c.doJSON(ctx, http.MethodGet, projectsRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return domain.PageResult[domain.Project]{}, err
	}

	items := make([]domain.Project, 0, len(resp.Items))
	for _, r := range resp.Items {
		items = append(items, r.toDomain())
	}
	return domain.PageResult[domain.Project]{
		Items:      items,
		Page:       resp.Page,
		PerPage:    resp.PerPage,
		TotalItems: resp.TotalItems,
		TotalPages: resp.TotalPages,
	}, nil
}

// GetProjectBySlug retrieves a project by its unique slug.
func (c *Client) GetProjectBySlug(ctx context.Context, slug string) (domain.Project, error) {
	if err := domain.ValidateSlug(slug); err != nil {
		return domain.Project{}, err
	}

	q := url.Values{}
	q.Set("filter", fmt.Sprintf("slug = '%s'", EscapeFilterValue(slug)))
	q.Set("perPage", "1")
	q.Set("page", "1")
	q.Set("skipTotal", "1")

	var resp pbListResponse[pbProjectRecord]
	if err := c.doJSON(ctx, http.MethodGet, projectsRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return domain.Project{}, err
	}
	if len(resp.Items) == 0 {
		return domain.Project{}, domain.NewNotFoundError(
			fmt.Sprintf("project %q not found", slug),
			"run 'mia project list' to see available projects or 'mia project create "+slug+"'",
		)
	}
	return resp.Items[0].toDomain(), nil
}

// UpdateProject updates a project's mutable fields.
func (c *Client) UpdateProject(ctx context.Context, id string, patch ProjectPatch) (domain.Project, error) {
	body := map[string]any{}
	if patch.Name != nil {
		if err := domain.ValidateProjectName(*patch.Name); err != nil {
			return domain.Project{}, err
		}
		body["name"] = *patch.Name
	}
	if patch.Description != nil {
		if err := domain.ValidateProjectDescription(*patch.Description); err != nil {
			return domain.Project{}, err
		}
		body["description"] = *patch.Description
	}
	if len(body) == 0 {
		return domain.Project{}, domain.NewUsageError("no project fields specified to update")
	}

	var rec pbProjectRecord
	path := fmt.Sprintf("%s/%s", projectsRecordsPath, url.PathEscape(id))
	if err := c.doJSON(ctx, http.MethodPatch, path, nil, body, &rec, authModeUser, ""); err != nil {
		return domain.Project{}, err
	}
	return rec.toDomain(), nil
}

// CountProjectMemories returns the number of memories linked to projectID.
func (c *Client) CountProjectMemories(ctx context.Context, projectID string) (int, error) {
	q := url.Values{}
	q.Set("filter", fmt.Sprintf("project = '%s'", EscapeFilterValue(projectID)))
	q.Set("page", "1")
	q.Set("perPage", "1")
	q.Set("fields", "id")

	var resp pbListResponse[struct {
		ID string `json:"id"`
	}]
	if err := c.doJSON(ctx, http.MethodGet, memoriesRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return 0, err
	}
	return resp.TotalItems, nil
}

// DeleteProject deletes a project record by ID.
func (c *Client) DeleteProject(ctx context.Context, id string) error {
	path := fmt.Sprintf("%s/%s", projectsRecordsPath, url.PathEscape(id))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil, authModeUser, "")
}

// DeleteProjectMemories deletes every memory linked to projectID by repeatedly fetching page 1.
func (c *Client) DeleteProjectMemories(ctx context.Context, projectID string) (int, error) {
	deleted := 0
	filter := fmt.Sprintf("project = '%s'", EscapeFilterValue(projectID))

	for iter := 0; iter < maxLoopIterations; iter++ {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		q := url.Values{}
		q.Set("filter", filter)
		q.Set("page", "1")
		q.Set("perPage", strconv.Itoa(batchPerPage))
		q.Set("fields", "id")
		q.Set("skipTotal", "1")

		var resp pbListResponse[struct {
			ID string `json:"id"`
		}]
		if err := c.doJSON(ctx, http.MethodGet, memoriesRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
			return deleted, err
		}
		if len(resp.Items) == 0 {
			return deleted, nil
		}
		for start := 0; start < len(resp.Items); start += batchChunkSize {
			end := start + batchChunkSize
			if end > len(resp.Items) {
				end = len(resp.Items)
			}
			chunk := resp.Items[start:end]

			if len(chunk) > 1 && !c.batchDisabled.Load() {
				reqs := make([]pbBatchRequest, 0, len(chunk))
				for _, item := range chunk {
					reqs = append(reqs, pbBatchRequest{
						Method: http.MethodDelete,
						URL:    fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(item.ID)),
					})
				}
				err := c.doBatch(ctx, reqs)
				if err == nil {
					deleted += len(chunk)
					continue
				}
				if !errors.Is(err, errBatchUnavailable) {
					return deleted, err
				}
			}

			for _, item := range chunk {
				if err := c.DeleteMemory(ctx, item.ID); err != nil {
					return deleted, err
				}
				deleted++
			}
		}
	}
	return deleted, fmt.Errorf("exceeded max pagination iterations (%d) while deleting project memories", maxLoopIterations)
}

// OrphanProjectMemories detaches every memory linked to projectID (making them global).
func (c *Client) OrphanProjectMemories(ctx context.Context, projectID string) (int, error) {
	orphaned := 0
	filter := fmt.Sprintf("project = '%s'", EscapeFilterValue(projectID))

	for iter := 0; iter < maxLoopIterations; iter++ {
		if err := ctx.Err(); err != nil {
			return orphaned, err
		}
		q := url.Values{}
		q.Set("filter", filter)
		q.Set("page", "1")
		q.Set("perPage", strconv.Itoa(batchPerPage))
		q.Set("fields", "id")
		q.Set("skipTotal", "1")

		var resp pbListResponse[struct {
			ID string `json:"id"`
		}]
		if err := c.doJSON(ctx, http.MethodGet, memoriesRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
			return orphaned, err
		}
		if len(resp.Items) == 0 {
			return orphaned, nil
		}
		for start := 0; start < len(resp.Items); start += batchChunkSize {
			end := start + batchChunkSize
			if end > len(resp.Items) {
				end = len(resp.Items)
			}
			chunk := resp.Items[start:end]

			if len(chunk) > 1 && !c.batchDisabled.Load() {
				reqs := make([]pbBatchRequest, 0, len(chunk))
				for _, item := range chunk {
					reqs = append(reqs, pbBatchRequest{
						Method: http.MethodPatch,
						URL:    fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(item.ID)),
						Body:   map[string]string{"project": ""},
					})
				}
				err := c.doBatch(ctx, reqs)
				if err == nil {
					orphaned += len(chunk)
					continue
				}
				if !errors.Is(err, errBatchUnavailable) {
					return orphaned, err
				}
			}

			for _, item := range chunk {
				path := fmt.Sprintf("%s/%s", memoriesRecordsPath, url.PathEscape(item.ID))
				if err := c.doJSON(ctx, http.MethodPatch, path, nil, map[string]string{"project": ""}, nil, authModeUser, ""); err != nil {
					return orphaned, err
				}
				orphaned++
			}
		}
	}
	return orphaned, fmt.Errorf("exceeded max pagination iterations (%d) while orphaning project memories", maxLoopIterations)
}
