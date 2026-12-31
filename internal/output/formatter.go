package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

// DefaultSnippetMaxLen is the default excerpt length for --snippet output.
const DefaultSnippetMaxLen = 160

// AuthStatusView represents non-secret auth status details for display/JSON output.
type AuthStatusView struct {
	Authenticated bool   `json:"authenticated"`
	URL           string `json:"url,omitempty"`
	ConfigPath    string `json:"config_path,omitempty"`
	TokenSource   string `json:"token_source"`
	Email         string `json:"email,omitempty"`
	UserID        string `json:"user_id,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	Expired       bool   `json:"expired"`
}

// ActionResult represents a compact confirmation payload for mutating commands.
type ActionResult struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	ID       string `json:"id,omitempty"`
	Message  string `json:"message"`
}

// Formatter renders CLI output as compact Markdown/plain-text or deterministic JSON.
type Formatter struct {
	Out    io.Writer
	ErrOut io.Writer
	JSON   bool
}

// NewFormatter creates a Formatter writing to out and errOut.
func NewFormatter(out, errOut io.Writer, jsonMode bool) *Formatter {
	return &Formatter{
		Out:    out,
		ErrOut: errOut,
		JSON:   jsonMode,
	}
}

// WriteError renders an error to ErrOut in JSON or concise plain-text format.
func (f *Formatter) WriteError(err error) {
	if err == nil {
		return
	}
	code := "error"
	msg := err.Error()
	hint := ""
	if appErr, ok := domain.AsAppError(err); ok {
		if appErr.Code != "" {
			code = appErr.Code
		}
		if appErr.Message != "" {
			msg = appErr.Message
		}
		hint = appErr.Hint
	}

	if f.JSON {
		payload := struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Hint    string `json:"hint,omitempty"`
			} `json:"error"`
		}{}
		payload.Error.Code = code
		payload.Error.Message = msg
		payload.Error.Hint = hint
		enc := json.NewEncoder(f.ErrOut)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(payload)
		return
	}

	_, _ = fmt.Fprintf(f.ErrOut, "error: %s\n", msg)
	if hint != "" {
		_, _ = fmt.Fprintf(f.ErrOut, "hint: %s\n", hint)
	}
}

func (f *Formatter) writeJSON(v any) error {
	enc := json.NewEncoder(f.Out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// WriteMemory outputs a single memory record (raw content, JSON, or compact Markdown).
func (f *Formatter) WriteMemory(m domain.Memory, raw bool) error {
	if raw {
		_, err := io.WriteString(f.Out, m.ContentValue())
		return err
	}
	if f.JSON {
		return f.writeJSON(m)
	}
	return f.writeMemoryText(m)
}

// WriteMemorySaved outputs a memory after add/update: full record when JSON or full is true,
// otherwise a minimal single-line confirmation.
func (f *Formatter) WriteMemorySaved(m domain.Memory, action string, full bool) error {
	if f.JSON || full {
		return f.WriteMemory(m, false)
	}
	verb := "saved"
	if action == "update" {
		verb = "updated"
	}
	if action == "add" && len(m.Attachments) > 0 {
		_, err := fmt.Fprintf(f.Out, "%s memory %s (%s)\n", verb, m.ID, formatAttachmentCountLabel(len(m.Attachments)))
		return err
	}
	_, err := fmt.Fprintf(f.Out, "%s memory %s\n", verb, m.ID)
	return err
}

// WriteMemoriesDetail outputs one or more full memory records.
func (f *Formatter) WriteMemoriesDetail(items []domain.Memory) error {
	if f.JSON {
		return f.writeJSON(items)
	}
	for i, m := range items {
		if i > 0 {
			if _, err := io.WriteString(f.Out, "\n===\n\n"); err != nil {
				return err
			}
		}
		if err := f.writeMemoryText(m); err != nil {
			return err
		}
	}
	return nil
}

func formatAttachmentCountLabel(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// FormatByteSize formats a byte count into a compact human-readable string.
func FormatByteSize(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	val := float64(n) / 1024.0
	for _, u := range units {
		if val < 1024.0 || u == units[len(units)-1] {
			return fmt.Sprintf("%.1f %s", val, u)
		}
		val /= 1024.0
	}
	return fmt.Sprintf("%d B", n)
}

func writeAttachmentLine(b *strings.Builder, a domain.Attachment) {
	fmt.Fprintf(b, "- [%s] %s (%s", a.ID, a.Filename, FormatByteSize(a.Size))
	if a.MimeType != "" {
		fmt.Fprintf(b, ", %s", a.MimeType)
	}
	b.WriteByte(')')
	if a.SourcePath != "" {
		fmt.Fprintf(b, " src: %s", a.SourcePath)
	}
	if a.Description != "" {
		fmt.Fprintf(b, " — %s", a.Description)
	}
	b.WriteByte('\n')
}

func (f *Formatter) writeMemoryText(m domain.Memory) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", m.Title)
	fmt.Fprintf(&b, "id: %s | scope: %s", m.ID, m.ScopeLabel())
	if len(m.Tags) > 0 {
		fmt.Fprintf(&b, " | tags: %s", strings.Join(m.Tags, ", "))
	}
	if m.Updated != "" {
		fmt.Fprintf(&b, " | updated: %s", m.Updated)
	}
	b.WriteByte('\n')
	if len(m.Attachments) > 0 {
		fmt.Fprintf(&b, "attachments (%d):\n", len(m.Attachments))
		for _, a := range m.Attachments {
			writeAttachmentLine(&b, a)
		}
	}
	b.WriteString("---\n")
	content := m.ContentValue()
	b.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		b.WriteByte('\n')
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteMemoryList outputs a paginated memory list (metadata, snippet, or full).
func (f *Formatter) WriteMemoryList(res domain.PageResult[domain.Memory], full, snippet bool) error {
	if f.JSON {
		return f.writeJSON(res)
	}
	if len(res.Items) == 0 {
		_, err := io.WriteString(f.Out, "No memories found.\n")
		return err
	}

	if full {
		var b strings.Builder
		for i, m := range res.Items {
			if i > 0 {
				b.WriteString("\n---\n\n")
			}
			fmt.Fprintf(&b, "## [%s] (%s) %s\n", m.ID, m.ScopeLabel(), m.Title)
			if len(m.Tags) > 0 {
				fmt.Fprintf(&b, "tags: %s | updated: %s\n", strings.Join(m.Tags, ", "), m.Updated)
			} else {
				fmt.Fprintf(&b, "updated: %s\n", m.Updated)
			}
			if len(m.Attachments) > 0 {
				fmt.Fprintf(&b, "attachments (%d):\n", len(m.Attachments))
				for _, a := range m.Attachments {
					writeAttachmentLine(&b, a)
				}
			}
			b.WriteByte('\n')
			c := m.ContentValue()
			b.WriteString(c)
			if !strings.HasSuffix(c, "\n") {
				b.WriteByte('\n')
			}
		}
		if res.TotalPages > 1 {
			fmt.Fprintf(&b, "\npage %d/%d (%d total)\n", res.Page, res.TotalPages, res.TotalItems)
		}
		_, err := io.WriteString(f.Out, b.String())
		return err
	}

	var b strings.Builder
	for _, m := range res.Items {
		fmt.Fprintf(&b, "- [%s] (%s) %s", m.ID, m.ScopeLabel(), m.Title)
		if len(m.Tags) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(m.Tags, ", "))
		}
		if m.AttachmentCount > 0 {
			fmt.Fprintf(&b, " (%s)", formatAttachmentCountLabel(m.AttachmentCount))
		}
		if m.Updated != "" {
			fmt.Fprintf(&b, " %s", m.Updated)
		}
		b.WriteByte('\n')
		if snippet && m.Snippet != "" {
			fmt.Fprintf(&b, "  %s\n", m.Snippet)
		}
	}
	if res.TotalPages > 1 {
		fmt.Fprintf(&b, "page %d/%d (%d total)\n", res.Page, res.TotalPages, res.TotalItems)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteAttachment outputs a single attachment metadata record.
func (f *Formatter) WriteAttachment(a domain.Attachment) error {
	if f.JSON {
		return f.writeJSON(a)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", a.Filename)
	fmt.Fprintf(&b, "id: %s | memory: %s | size: %s", a.ID, a.MemoryID, FormatByteSize(a.Size))
	if a.MimeType != "" {
		fmt.Fprintf(&b, " | mime: %s", a.MimeType)
	}
	if a.Updated != "" {
		fmt.Fprintf(&b, " | updated: %s", a.Updated)
	}
	b.WriteByte('\n')
	if a.SourcePath != "" {
		fmt.Fprintf(&b, "source_path: %s\n", a.SourcePath)
	}
	if a.Description != "" {
		fmt.Fprintf(&b, "description: %s\n", a.Description)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteAttachments outputs one or more attachment records (e.g. after upload).
func (f *Formatter) WriteAttachments(items []domain.Attachment) error {
	if f.JSON {
		if items == nil {
			items = []domain.Attachment{}
		}
		return f.writeJSON(items)
	}
	if len(items) == 0 {
		_, err := io.WriteString(f.Out, "No attachments.\n")
		return err
	}
	if len(items) == 1 {
		return f.WriteAttachment(items[0])
	}
	var b strings.Builder
	for _, a := range items {
		writeAttachmentLine(&b, a)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteAttachmentSaved outputs a single attachment after add/update: full metadata when JSON or full is true,
// otherwise a minimal single-line confirmation.
func (f *Formatter) WriteAttachmentSaved(a domain.Attachment, action string, full bool) error {
	if f.JSON || full {
		return f.WriteAttachment(a)
	}
	verb := "saved"
	if action == "update" {
		verb = "updated"
	}
	_, err := fmt.Fprintf(f.Out, "%s attachment %s\n", verb, a.ID)
	return err
}

// WriteAttachmentsSaved outputs one or more attachments after upload: full metadata when JSON or full is true,
// otherwise a minimal single-line confirmation.
func (f *Formatter) WriteAttachmentsSaved(items []domain.Attachment, full bool) error {
	if f.JSON || full {
		return f.WriteAttachments(items)
	}
	if len(items) == 0 {
		_, err := io.WriteString(f.Out, "No attachments.\n")
		return err
	}
	if len(items) == 1 {
		return f.WriteAttachmentSaved(items[0], "add", false)
	}
	ids := make([]string, 0, len(items))
	for _, a := range items {
		ids = append(ids, a.ID)
	}
	_, err := fmt.Fprintf(f.Out, "saved %d attachments (%s)\n", len(items), strings.Join(ids, ", "))
	return err
}

// WriteAttachmentList outputs a paginated list of attachments.
func (f *Formatter) WriteAttachmentList(res domain.PageResult[domain.Attachment]) error {
	if f.JSON {
		return f.writeJSON(res)
	}
	if len(res.Items) == 0 {
		_, err := io.WriteString(f.Out, "No attachments found.\n")
		return err
	}
	var b strings.Builder
	for _, a := range res.Items {
		fmt.Fprintf(&b, "- [%s] %s (%s", a.ID, a.Filename, FormatByteSize(a.Size))
		if a.MimeType != "" {
			fmt.Fprintf(&b, ", %s", a.MimeType)
		}
		b.WriteByte(')')
		if a.SourcePath != "" {
			fmt.Fprintf(&b, " src: %s", a.SourcePath)
		}
		if a.Description != "" {
			fmt.Fprintf(&b, " — %s", a.Description)
		}
		if a.Updated != "" {
			fmt.Fprintf(&b, " %s", a.Updated)
		}
		b.WriteByte('\n')
	}
	if res.TotalPages > 1 {
		fmt.Fprintf(&b, "page %d/%d (%d total)\n", res.Page, res.TotalPages, res.TotalItems)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteDownloadResult outputs a single download result summary.
func (f *Formatter) WriteDownloadResult(r domain.DownloadResult) error {
	if f.JSON {
		return f.writeJSON(r)
	}
	_, err := fmt.Fprintf(f.Out, "downloaded %s (%s) -> %s\n", r.Filename, FormatByteSize(r.Size), r.Path)
	return err
}

// WriteDownloadResults outputs batch download results.
func (f *Formatter) WriteDownloadResults(items []domain.DownloadResult) error {
	if f.JSON {
		if items == nil {
			items = []domain.DownloadResult{}
		}
		return f.writeJSON(items)
	}
	if len(items) == 0 {
		_, err := io.WriteString(f.Out, "No attachments found.\n")
		return err
	}
	var b strings.Builder
	for _, r := range items {
		fmt.Fprintf(&b, "downloaded %s (%s) -> %s\n", r.Filename, FormatByteSize(r.Size), r.Path)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteProject outputs a single project record.
func (f *Formatter) WriteProject(p domain.Project) error {
	if f.JSON {
		return f.writeJSON(p)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", p.Slug)
	fmt.Fprintf(&b, "id: %s", p.ID)
	if p.Name != "" {
		fmt.Fprintf(&b, " | name: %s", p.Name)
	}
	if p.MemoryCount != nil {
		fmt.Fprintf(&b, " | memories: %d", *p.MemoryCount)
	}
	if p.Updated != "" {
		fmt.Fprintf(&b, " | updated: %s", p.Updated)
	}
	b.WriteByte('\n')
	if p.Description != "" {
		fmt.Fprintf(&b, "%s\n", p.Description)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteProjectSaved outputs a project after create/update: full metadata when JSON or full is true,
// otherwise a minimal single-line confirmation.
func (f *Formatter) WriteProjectSaved(p domain.Project, action string, full bool) error {
	if f.JSON || full {
		return f.WriteProject(p)
	}
	verb := "created"
	if action == "update" {
		verb = "updated"
	}
	_, err := fmt.Fprintf(f.Out, "%s project %q\n", verb, p.Slug)
	return err
}

// WriteProjectList outputs a paginated list of projects.
func (f *Formatter) WriteProjectList(res domain.PageResult[domain.Project]) error {
	if f.JSON {
		return f.writeJSON(res)
	}
	if len(res.Items) == 0 {
		_, err := io.WriteString(f.Out, "No projects found.\n")
		return err
	}
	var b strings.Builder
	for _, p := range res.Items {
		fmt.Fprintf(&b, "- %s (%s)", p.Slug, p.ID)
		if p.Name != "" {
			fmt.Fprintf(&b, " — %s", p.Name)
		}
		if p.Description != "" {
			fmt.Fprintf(&b, ": %s", p.Description)
		}
		b.WriteByte('\n')
	}
	if res.TotalPages > 1 {
		fmt.Fprintf(&b, "page %d/%d (%d total)\n", res.Page, res.TotalPages, res.TotalItems)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteAction outputs a concise confirmation message for mutating commands.
func (f *Formatter) WriteAction(action, resource, id, message string) error {
	if f.JSON {
		return f.writeJSON(ActionResult{
			Action:   action,
			Resource: resource,
			ID:       id,
			Message:  message,
		})
	}
	_, err := fmt.Fprintf(f.Out, "%s\n", message)
	return err
}

// WriteConfigPath outputs the active config file path as plain text or JSON.
func (f *Formatter) WriteConfigPath(path string) error {
	if f.JSON {
		return f.writeJSON(struct {
			ConfigPath string `json:"config_path"`
		}{
			ConfigPath: path,
		})
	}
	_, err := fmt.Fprintf(f.Out, "%s\n", path)
	return err
}

// WriteAuthStatus outputs non-secret auth status information (never prints the raw JWT).
func (f *Formatter) WriteAuthStatus(s AuthStatusView) error {
	if f.JSON {
		return f.writeJSON(s)
	}
	var b strings.Builder
	state := "unauthenticated"
	if s.Authenticated {
		if s.Expired {
			state = "expired"
		} else {
			state = "authenticated"
		}
	}
	fmt.Fprintf(&b, "status: %s\n", state)
	if s.URL != "" {
		fmt.Fprintf(&b, "url: %s\n", s.URL)
	}
	if s.Email != "" {
		fmt.Fprintf(&b, "email: %s\n", s.Email)
	}
	if s.UserID != "" {
		fmt.Fprintf(&b, "user_id: %s\n", s.UserID)
	}
	fmt.Fprintf(&b, "token_source: %s\n", s.TokenSource)
	if s.ExpiresAt != "" {
		fmt.Fprintf(&b, "expires_at: %s\n", s.ExpiresAt)
	}
	if s.ConfigPath != "" {
		fmt.Fprintf(&b, "config: %s\n", s.ConfigPath)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// WriteSetupReport outputs the result of running mia setup.
func (f *Formatter) WriteSetupReport(r domain.SetupReport) error {
	if f.JSON {
		return f.writeJSON(r)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "setup complete: %s\n", r.URL)
	for _, col := range r.Collections {
		fmt.Fprintf(&b, "- collection %s (%s): %s\n", col.Name, col.ID, col.Status)
	}
	if r.UserCreated {
		fmt.Fprintf(&b, "- user created: %s (%s)\n", r.UserEmail, r.UserID)
	}
	if r.URLSaved {
		fmt.Fprintf(&b, "- saved url to %s\n", r.ConfigPath)
	}
	_, err := io.WriteString(f.Out, b.String())
	return err
}

// ExtractSnippet collapses whitespace and extracts an excerpt up to maxLen runes,
// centered around the first matching query term when query is non-empty.
func ExtractSnippet(content, query string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = DefaultSnippetMaxLen
	}
	flat := strings.Join(strings.Fields(content), " ")
	if flat == "" {
		return ""
	}
	runes := []rune(flat)
	if len(runes) <= maxLen {
		return flat
	}

	matchIdx := -1
	if query != "" {
		lowerFlat := strings.ToLower(flat)
		for _, tok := range pocketbase.TokenizeQuery(query) {
			idx := strings.Index(lowerFlat, strings.ToLower(tok))
			if idx >= 0 {
				runeIdx := utf8.RuneCountInString(lowerFlat[:idx])
				if matchIdx == -1 || runeIdx < matchIdx {
					matchIdx = runeIdx
				}
			}
		}
	}

	if matchIdx < 0 {
		if maxLen <= 3 {
			return string(runes[:maxLen])
		}
		return string(runes[:maxLen-3]) + "..."
	}

	half := maxLen / 2
	start := matchIdx - half
	if start < 0 {
		start = 0
	}
	end := start + maxLen
	if end > len(runes) {
		end = len(runes)
		start = end - maxLen
		if start < 0 {
			start = 0
		}
	}

	excerpt := string(runes[start:end])
	if start > 0 {
		excerpt = "..." + strings.TrimLeft(excerpt, " ")
	}
	if end < len(runes) {
		excerpt = strings.TrimRight(excerpt, " ") + "..."
	}
	return excerpt
}
