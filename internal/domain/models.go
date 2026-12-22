package domain

import "time"

// ScopeKind identifies which project/global memory scope an operation targets.
type ScopeKind int

const (
	ScopeUnknown ScopeKind = iota
	ScopeProject
	ScopeGlobal
	ScopeProjectAndGlobal
	ScopeAll
)

// String returns a human-readable scope name.
func (k ScopeKind) String() string {
	switch k {
	case ScopeProject:
		return "project"
	case ScopeGlobal:
		return "global"
	case ScopeProjectAndGlobal:
		return "project+global"
	case ScopeAll:
		return "all"
	default:
		return "unknown"
	}
}

// Scope represents the resolved target scope for a read or write operation.
type Scope struct {
	Kind        ScopeKind
	ProjectSlug string
}

// Project represents a project record stored in PocketBase.
type Project struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Created     string `json:"created"`
	Updated     string `json:"updated"`
	MemoryCount *int   `json:"memory_count,omitempty"`
}

// Attachment represents a file attachment record linked to a memory in PocketBase.
type Attachment struct {
	ID           string `json:"id"`
	MemoryID     string `json:"memory_id"`
	Filename     string `json:"filename"`
	SourcePath   string `json:"source_path,omitempty"`
	Description  string `json:"description,omitempty"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mime_type,omitempty"`
	Created      string `json:"created"`
	Updated      string `json:"updated"`
	StoredFile   string `json:"-"` // PocketBase generated filename for /api/files/...
	CollectionID string `json:"-"` // PocketBase collection ID/name for /api/files/...
}

// DownloadResult summarizes a downloaded attachment written to disk.
type DownloadResult struct {
	ID       string `json:"id"`
	MemoryID string `json:"memory_id"`
	Filename string `json:"filename"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime_type,omitempty"`
}

// Memory represents a memory record stored in PocketBase.
// Content is nil when omitted (e.g., progressive disclosure metadata lists).
type Memory struct {
	ID              string       `json:"id"`
	ProjectID       string       `json:"project_id,omitempty"`
	ProjectSlug     string       `json:"project,omitempty"`
	Title           string       `json:"title"`
	Content         *string      `json:"content,omitempty"`
	Tags            []string     `json:"tags"`
	AttachmentCount int          `json:"attachment_count"`
	Attachments     []Attachment `json:"attachments,omitempty"`
	Created         string       `json:"created"`
	Updated         string       `json:"updated"`
	Snippet         string       `json:"snippet,omitempty"`
}

// ScopeLabel returns the project slug or "global" for display purposes.
func (m Memory) ScopeLabel() string {
	if m.ProjectSlug != "" {
		return m.ProjectSlug
	}
	if m.ProjectID == "" {
		return "global"
	}
	return m.ProjectID
}

// ContentValue returns the dereferenced content string, or empty if omitted.
func (m Memory) ContentValue() string {
	if m.Content == nil {
		return ""
	}
	return *m.Content
}

// PageResult holds a paginated collection response.
type PageResult[T any] struct {
	Items      []T `json:"items"`
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

// AuthSession represents an authenticated PocketBase user session.
type AuthSession struct {
	Token     string
	UserID    string
	Email     string
	ExpiresAt time.Time
}

// CollectionStatus summarizes the setup result for a single PocketBase collection.
type CollectionStatus struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Status string `json:"status"` // "verified", "exists", "created", or "updated"
}

// SetupReport summarizes the result of running mia setup.
type SetupReport struct {
	URL         string             `json:"url"`
	Collections []CollectionStatus `json:"collections"`
	UserCreated bool               `json:"user_created"`
	UserEmail   string             `json:"user_email,omitempty"`
	UserID      string             `json:"user_id,omitempty"`
	URLSaved    bool               `json:"url_saved"`
	ConfigPath  string             `json:"config_path,omitempty"`
}
