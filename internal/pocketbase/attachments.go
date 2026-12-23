package pocketbase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	attachmentsRecordsPath = "/api/collections/attachments/records"
	filesTokenPath         = "/api/files/token"
	filesDownloadPrefix    = "/api/files"
)

type pbAttachmentRecord struct {
	ID           string `json:"id"`
	CollectionID string `json:"collectionId"`
	Memory       string `json:"memory"`
	File         string `json:"file"`
	Filename     string `json:"filename"`
	SourcePath   string `json:"source_path"`
	Description  string `json:"description"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mime_type"`
	Created      string `json:"created"`
	Updated      string `json:"updated"`
}

func (r pbAttachmentRecord) toDomain() domain.Attachment {
	colID := r.CollectionID
	if colID == "" {
		colID = "attachments"
	}
	return domain.Attachment{
		ID:           r.ID,
		MemoryID:     r.Memory,
		Filename:     r.Filename,
		SourcePath:   r.SourcePath,
		Description:  r.Description,
		Size:         r.Size,
		MimeType:     r.MimeType,
		Created:      NormalizeTimestamp(r.Created),
		Updated:      NormalizeTimestamp(r.Updated),
		StoredFile:   r.File,
		CollectionID: colID,
	}
}

// UploadAttachmentInput holds validated parameters for uploading or replacing an attachment.
type UploadAttachmentInput struct {
	MemoryID    string
	Filename    string
	SourcePath  string
	Description string
	MimeType    string
	Size        int64
	Reader      io.Reader
}

// AttachmentPatch specifies partial metadata updates for an attachment record.
type AttachmentPatch struct {
	Filename    *string
	SourcePath  *string
	Description *string
}

// ListAttachmentsOptions configures listing attachments belonging to a memory.
type ListAttachmentsOptions struct {
	MemoryID string
	Page     int
	PerPage  int
	Sort     string
}

func buildAttachmentMultipart(fields map[string]string, filename string, fileData io.Reader, maxBytes int64) ([]byte, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			_ = mw.Close()
			return nil, "", fmt.Errorf("write multipart field %s: %w", k, err)
		}
	}

	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		_ = mw.Close()
		return nil, "", fmt.Errorf("create multipart file field: %w", err)
	}

	limited := io.LimitReader(fileData, maxBytes+1)
	written, err := io.Copy(fw, limited)
	if err != nil {
		_ = mw.Close()
		return nil, "", fmt.Errorf("copy attachment bytes: %w", err)
	}
	if written > maxBytes {
		_ = mw.Close()
		return nil, "", domain.ValidateAttachmentSize(written)
	}

	if err := mw.Close(); err != nil {
		return nil, "", fmt.Errorf("finalize multipart payload: %w", err)
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

func validateUploadInput(input UploadAttachmentInput, requireMemory bool) error {
	if requireMemory && strings.TrimSpace(input.MemoryID) == "" {
		return domain.NewUsageError("memory ID is required for attachment upload")
	}
	if err := domain.ValidateFilename(input.Filename); err != nil {
		return err
	}
	if err := domain.ValidateSourcePath(input.SourcePath); err != nil {
		return err
	}
	if err := domain.ValidateAttachmentDescription(input.Description); err != nil {
		return err
	}
	if err := domain.ValidateAttachmentSize(input.Size); err != nil {
		return err
	}
	if input.Reader == nil {
		return domain.NewUsageError("attachment content reader cannot be nil")
	}
	return nil
}

// CreateAttachment uploads a new protected file attachment linked to a memory.
func (c *Client) CreateAttachment(ctx context.Context, input UploadAttachmentInput) (domain.Attachment, error) {
	if err := validateUploadInput(input, true); err != nil {
		return domain.Attachment{}, err
	}

	fields := map[string]string{
		"memory":      input.MemoryID,
		"filename":    input.Filename,
		"source_path": input.SourcePath,
		"description": input.Description,
		"size":        strconv.FormatInt(input.Size, 10),
		"mime_type":   input.MimeType,
	}
	bodyBytes, contentType, err := buildAttachmentMultipart(fields, input.Filename, input.Reader, domain.MaxAttachmentBytes)
	if err != nil {
		return domain.Attachment{}, err
	}

	var rec pbAttachmentRecord
	if err := c.doMultipartWithRetry(ctx, http.MethodPost, attachmentsRecordsPath, nil, bodyBytes, contentType, &rec, authModeUser, "", true); err != nil {
		if appErr, ok := domain.AsAppError(err); ok && appErr.ExitCode == domain.ExitConflict {
			return domain.Attachment{}, appErr.WithHint("pass --replace to overwrite the existing attachment in place, or --name to use a different filename")
		}
		return domain.Attachment{}, err
	}
	return rec.toDomain(), nil
}

// ReplaceAttachment updates an existing attachment record in place (preserving its ID and created timestamp).
func (c *Client) ReplaceAttachment(ctx context.Context, id string, input UploadAttachmentInput, updateDescription bool) (domain.Attachment, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Attachment{}, domain.NewUsageError("attachment ID is required")
	}
	if err := validateUploadInput(input, false); err != nil {
		return domain.Attachment{}, err
	}

	fields := map[string]string{
		"filename":    input.Filename,
		"source_path": input.SourcePath,
		"size":        strconv.FormatInt(input.Size, 10),
		"mime_type":   input.MimeType,
	}
	if updateDescription {
		fields["description"] = input.Description
	}
	bodyBytes, contentType, err := buildAttachmentMultipart(fields, input.Filename, input.Reader, domain.MaxAttachmentBytes)
	if err != nil {
		return domain.Attachment{}, err
	}

	path := fmt.Sprintf("%s/%s", attachmentsRecordsPath, url.PathEscape(id))
	var rec pbAttachmentRecord
	if err := c.doMultipartWithRetry(ctx, http.MethodPatch, path, nil, bodyBytes, contentType, &rec, authModeUser, "", true); err != nil {
		return domain.Attachment{}, err
	}
	return rec.toDomain(), nil
}

// GetAttachment fetches metadata for a single attachment record by ID.
func (c *Client) GetAttachment(ctx context.Context, id string) (domain.Attachment, error) {
	path := fmt.Sprintf("%s/%s", attachmentsRecordsPath, url.PathEscape(id))
	var rec pbAttachmentRecord
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &rec, authModeUser, ""); err != nil {
		return domain.Attachment{}, err
	}
	return rec.toDomain(), nil
}

// FindAttachmentByFilename looks up an attachment by memory ID and exact filename.
func (c *Client) FindAttachmentByFilename(ctx context.Context, memoryID, filename string) (domain.Attachment, bool, error) {
	q := url.Values{}
	q.Set("filter", fmt.Sprintf("(memory = '%s' && filename = '%s')", EscapeFilterValue(memoryID), EscapeFilterValue(filename)))
	q.Set("page", "1")
	q.Set("perPage", "1")
	q.Set("skipTotal", "1")

	var resp pbListResponse[pbAttachmentRecord]
	if err := c.doJSON(ctx, http.MethodGet, attachmentsRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return domain.Attachment{}, false, err
	}
	if len(resp.Items) == 0 {
		return domain.Attachment{}, false, nil
	}
	return resp.Items[0].toDomain(), true, nil
}

// ListAttachments returns a paginated list of attachments for a given memory.
func (c *Client) ListAttachments(ctx context.Context, opts ListAttachmentsOptions) (domain.PageResult[domain.Attachment], error) {
	if strings.TrimSpace(opts.MemoryID) == "" {
		return domain.PageResult[domain.Attachment]{}, domain.NewUsageError("memory ID is required")
	}
	page := opts.Page
	if page <= 0 {
		page = 1
	}
	perPage := opts.PerPage
	if perPage <= 0 {
		perPage = 50
	}
	sortExpr := opts.Sort
	if sortExpr == "" {
		sortExpr = "created,id"
	}

	q := url.Values{}
	q.Set("filter", fmt.Sprintf("memory = '%s'", EscapeFilterValue(opts.MemoryID)))
	q.Set("page", strconv.Itoa(page))
	q.Set("perPage", strconv.Itoa(perPage))
	q.Set("sort", sortExpr)

	var resp pbListResponse[pbAttachmentRecord]
	if err := c.doJSON(ctx, http.MethodGet, attachmentsRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
		return domain.PageResult[domain.Attachment]{}, err
	}

	items := make([]domain.Attachment, 0, len(resp.Items))
	for _, r := range resp.Items {
		items = append(items, r.toDomain())
	}
	return domain.PageResult[domain.Attachment]{
		Items:      items,
		Page:       resp.Page,
		PerPage:    resp.PerPage,
		TotalItems: resp.TotalItems,
		TotalPages: resp.TotalPages,
	}, nil
}

// ListAllMemoryAttachments fetches all attachments belonging to a memory using large pages and skipTotal=1.
func (c *Client) ListAllMemoryAttachments(ctx context.Context, memoryID string) ([]domain.Attachment, error) {
	if strings.TrimSpace(memoryID) == "" {
		return nil, domain.NewUsageError("memory ID is required")
	}
	var all []domain.Attachment
	filter := fmt.Sprintf("memory = '%s'", EscapeFilterValue(memoryID))

	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("filter", filter)
		q.Set("page", strconv.Itoa(page))
		q.Set("perPage", strconv.Itoa(batchPerPage))
		q.Set("sort", "created,id")
		q.Set("skipTotal", "1")

		var resp pbListResponse[pbAttachmentRecord]
		if err := c.doJSON(ctx, http.MethodGet, attachmentsRecordsPath, q, nil, &resp, authModeUser, ""); err != nil {
			return nil, err
		}
		for _, r := range resp.Items {
			all = append(all, r.toDomain())
		}
		if len(resp.Items) < batchPerPage {
			break
		}
	}
	return all, nil
}

// UpdateAttachment applies a partial metadata update without re-uploading file bytes.
func (c *Client) UpdateAttachment(ctx context.Context, id string, patch AttachmentPatch) (domain.Attachment, error) {
	body := map[string]any{}
	if patch.Filename != nil {
		if err := domain.ValidateFilename(*patch.Filename); err != nil {
			return domain.Attachment{}, err
		}
		body["filename"] = *patch.Filename
	}
	if patch.SourcePath != nil {
		if err := domain.ValidateSourcePath(*patch.SourcePath); err != nil {
			return domain.Attachment{}, err
		}
		body["source_path"] = *patch.SourcePath
	}
	if patch.Description != nil {
		if err := domain.ValidateAttachmentDescription(*patch.Description); err != nil {
			return domain.Attachment{}, err
		}
		body["description"] = *patch.Description
	}
	if len(body) == 0 {
		return domain.Attachment{}, domain.NewUsageError("no attachment fields specified to update")
	}

	path := fmt.Sprintf("%s/%s", attachmentsRecordsPath, url.PathEscape(id))
	var rec pbAttachmentRecord
	if err := c.doJSON(ctx, http.MethodPatch, path, nil, body, &rec, authModeUser, ""); err != nil {
		if appErr, ok := domain.AsAppError(err); ok && appErr.ExitCode == domain.ExitConflict {
			return domain.Attachment{}, appErr.WithHint("another attachment on this memory already uses that filename")
		}
		return domain.Attachment{}, err
	}
	return rec.toDomain(), nil
}

// DeleteAttachment permanently deletes a single attachment record by ID.
func (c *Client) DeleteAttachment(ctx context.Context, id string) error {
	path := fmt.Sprintf("%s/%s", attachmentsRecordsPath, url.PathEscape(id))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil, authModeUser, "")
}

// DeleteAttachments permanently deletes multiple attachment records using PocketBase's
// transactional /api/batch endpoint when available, falling back sequentially otherwise.
func (c *Client) DeleteAttachments(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		return c.DeleteAttachment(ctx, ids[0])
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
					URL:    fmt.Sprintf("%s/%s", attachmentsRecordsPath, url.PathEscape(id)),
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
			if err := c.DeleteAttachment(ctx, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetFileToken requests a short-lived PocketBase token for downloading protected files.
func (c *Client) GetFileToken(ctx context.Context) (string, error) {
	var resp struct {
		Token string `json:"token"`
	}
	if err := c.doJSON(ctx, http.MethodPost, filesTokenPath, nil, nil, &resp, authModeUser, ""); err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Token) == "" {
		return "", domain.NewNetworkError("server returned an empty file token", nil)
	}
	return resp.Token, nil
}

// DownloadAttachment streams a protected attachment file from PocketBase into dst.
// When fileToken is empty, a fresh short-lived file token is requested automatically.
func (c *Client) DownloadAttachment(ctx context.Context, att domain.Attachment, fileToken string, dst io.Writer) error {
	if att.ID == "" || att.StoredFile == "" {
		return domain.NewUsageError(fmt.Sprintf("attachment %q is missing stored file metadata", att.ID))
	}
	tok := strings.TrimSpace(fileToken)
	if tok == "" {
		var err error
		tok, err = c.GetFileToken(ctx)
		if err != nil {
			return err
		}
	}
	col := att.CollectionID
	if col == "" {
		col = "attachments"
	}
	path := fmt.Sprintf("%s/%s/%s/%s",
		filesDownloadPrefix,
		url.PathEscape(col),
		url.PathEscape(att.ID),
		url.PathEscape(att.StoredFile),
	)
	q := url.Values{}
	q.Set("token", tok)
	return c.doStreamDownload(ctx, path, q, dst)
}
