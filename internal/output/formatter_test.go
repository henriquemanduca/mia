package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquemanduca/mia/internal/domain"
)

func strPtr(s string) *string { return &s }

func TestExtractSnippet(t *testing.T) {
	short := "Short memory text."
	if got := ExtractSnippet(short, "", 160); got != short {
		t.Fatalf("short snippet = %q", got)
	}

	long := strings.Repeat("alpha ", 30) + "targetword " + strings.Repeat("omega ", 30)
	snip := ExtractSnippet(long, "targetword", 80)
	if !strings.Contains(snip, "targetword") {
		t.Fatalf("snippet missing query match: %q", snip)
	}
	if !strings.HasPrefix(snip, "...") || !strings.HasSuffix(snip, "...") {
		t.Fatalf("expected ellipses on centered snippet: %q", snip)
	}
	// Prefix/suffix ellipses add up to 6 chars around the window.
	if len([]rune(snip)) > 86 {
		t.Fatalf("snippet unexpectedly long: %d (%q)", len([]rune(snip)), snip)
	}

	noMatch := ExtractSnippet(long, "nonexistent", 40)
	if !strings.HasSuffix(noMatch, "...") {
		t.Fatalf("expected trailing ellipsis: %q", noMatch)
	}
}

func TestFormatterMemoryListProgressiveDisclosure(t *testing.T) {
	page := domain.PageResult[domain.Memory]{
		Items: []domain.Memory{
			{
				ID:          "m1",
				ProjectID:   "p1",
				ProjectSlug: "mia",
				Title:       "Use PocketBase",
				Tags:        []string{"adr", "backend"},
				Updated:     "2026-12-20T16:20:00Z",
				Snippet:     "We chose PocketBase v0.23+...",
			},
			{
				ID:      "m2",
				Title:   "Global convention",
				Tags:    []string{},
				Updated: "2026-12-20T15:00:00Z",
			},
		},
		Page:       1,
		PerPage:    20,
		TotalItems: 2,
		TotalPages: 1,
	}

	// Text metadata mode.
	var out bytes.Buffer
	f := NewFormatter(&out, &bytes.Buffer{}, false)
	if err := f.WriteMemoryList(page, false, false); err != nil {
		t.Fatalf("WriteMemoryList text: %v", err)
	}
	got := out.String()
	wantLine1 := "- [m1] (mia) Use PocketBase [adr, backend] 2026-12-20T16:20:00Z"
	wantLine2 := "- [m2] (global) Global convention 2026-12-20T15:00:00Z"
	if !strings.Contains(got, wantLine1) || !strings.Contains(got, wantLine2) {
		t.Fatalf("unexpected text list:\n%s", got)
	}
	if strings.Contains(got, "We chose PocketBase") {
		t.Fatalf("snippet should be omitted when snippet=false:\n%s", got)
	}

	// Text snippet mode.
	out.Reset()
	if err := f.WriteMemoryList(page, false, true); err != nil {
		t.Fatalf("WriteMemoryList snippet: %v", err)
	}
	if !strings.Contains(out.String(), "  We chose PocketBase v0.23+...") {
		t.Fatalf("expected indented snippet:\n%s", out.String())
	}

	// JSON metadata mode omits content key completely.
	out.Reset()
	jf := NewFormatter(&out, &bytes.Buffer{}, true)
	if err := jf.WriteMemoryList(page, false, false); err != nil {
		t.Fatalf("WriteMemoryList json: %v", err)
	}
	if strings.Contains(out.String(), `"content"`) {
		t.Fatalf("JSON metadata list should omit content:\n%s", out.String())
	}
}

func TestFormatterGetRawAndError(t *testing.T) {
	m := domain.Memory{
		ID:          "m1",
		ProjectSlug: "mia",
		Title:       "Title",
		Content:     strPtr("raw line 1\nraw line 2"),
		Tags:        []string{"doc"},
		Updated:     "2026-12-20T16:20:00Z",
	}

	var out, errBuf bytes.Buffer
	f := NewFormatter(&out, &errBuf, false)
	if err := f.WriteMemory(m, true); err != nil {
		t.Fatalf("WriteMemory raw: %v", err)
	}
	if out.String() != "raw line 1\nraw line 2" {
		t.Fatalf("raw output = %q", out.String())
	}

	// Structured JSON error.
	jf := NewFormatter(&out, &errBuf, true)
	jf.WriteError(domain.NewAuthError("token expired", "run mia auth login"))
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal(errBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid error JSON %q: %v", errBuf.String(), err)
	}
	if parsed.Error.Code != "auth_error" || parsed.Error.Message != "token expired" || parsed.Error.Hint != "run mia auth login" {
		t.Fatalf("unexpected error JSON: %+v", parsed)
	}
}

func TestFormatterAttachmentsAndByteSize(t *testing.T) {
	if got := FormatByteSize(0); got != "0 B" {
		t.Fatalf("FormatByteSize(0) = %q", got)
	}
	if got := FormatByteSize(512); got != "512 B" {
		t.Fatalf("FormatByteSize(512) = %q", got)
	}
	if got := FormatByteSize(2048); got != "2.0 KiB" {
		t.Fatalf("FormatByteSize(2048) = %q", got)
	}
	if got := FormatByteSize(1536 * 1024); got != "1.5 MiB" {
		t.Fatalf("FormatByteSize(1.5 MiB) = %q", got)
	}

	att := domain.Attachment{
		ID:          "att_1",
		MemoryID:    "m1",
		Filename:    "memory.go",
		SourcePath:  "internal/cli/memory.go",
		Description: "CLI snapshot",
		Size:        4096,
		MimeType:    "text/plain",
		Updated:     "2026-12-22T10:00:00Z",
	}

	// Memory list shows compact file count only when AttachmentCount > 0.
	page := domain.PageResult[domain.Memory]{
		Items: []domain.Memory{
			{ID: "m1", ProjectSlug: "mia", Title: "With one", Tags: []string{"doc"}, AttachmentCount: 1, Updated: "2026-12-22T10:00:00Z"},
			{ID: "m2", ProjectSlug: "mia", Title: "With two", Tags: []string{}, AttachmentCount: 2, Updated: "2026-12-22T09:00:00Z"},
			{ID: "m3", ProjectSlug: "mia", Title: "No files", Tags: []string{}, AttachmentCount: 0, Updated: "2026-12-22T08:00:00Z"},
		},
		Page: 1, PerPage: 20, TotalItems: 3, TotalPages: 1,
	}
	var out bytes.Buffer
	f := NewFormatter(&out, &bytes.Buffer{}, false)
	if err := f.WriteMemoryList(page, false, false); err != nil {
		t.Fatalf("WriteMemoryList: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "- [m1] (mia) With one [doc] (1 file) 2026-12-22T10:00:00Z") {
		t.Fatalf("missing (1 file):\n%s", text)
	}
	if !strings.Contains(text, "- [m2] (mia) With two (2 files) 2026-12-22T09:00:00Z") {
		t.Fatalf("missing (2 files):\n%s", text)
	}
	if !strings.Contains(text, "- [m3] (mia) No files 2026-12-22T08:00:00Z") {
		t.Fatalf("unexpected file count on 0 attachments:\n%s", text)
	}

	// JSON list includes attachment_count.
	out.Reset()
	jf := NewFormatter(&out, &bytes.Buffer{}, true)
	if err := jf.WriteMemoryList(page, false, false); err != nil {
		t.Fatalf("WriteMemoryList json: %v", err)
	}
	if !strings.Contains(out.String(), `"attachment_count": 2`) {
		t.Fatalf("missing attachment_count in JSON:\n%s", out.String())
	}

	// Memory get renders attachments in text mode, omits them in --raw mode.
	mem := domain.Memory{
		ID: "m1", ProjectSlug: "mia", Title: "Doc", Content: strPtr("body text"),
		AttachmentCount: 1, Attachments: []domain.Attachment{att}, Updated: "2026-12-22T10:00:00Z",
	}
	out.Reset()
	if err := f.WriteMemory(mem, false); err != nil {
		t.Fatalf("WriteMemory text: %v", err)
	}
	if !strings.Contains(out.String(), "attachments (1):") || !strings.Contains(out.String(), "src: internal/cli/memory.go") || !strings.Contains(out.String(), "— CLI snapshot") {
		t.Fatalf("unexpected memory text with attachments:\n%s", out.String())
	}
	out.Reset()
	if err := f.WriteMemory(mem, true); err != nil {
		t.Fatalf("WriteMemory raw: %v", err)
	}
	if out.String() != "body text" {
		t.Fatalf("raw mode leaked attachments: %q", out.String())
	}

	// WriteAttachment / WriteAttachmentList / WriteDownloadResults.
	out.Reset()
	if err := f.WriteAttachment(att); err != nil {
		t.Fatalf("WriteAttachment: %v", err)
	}
	if !strings.Contains(out.String(), "# memory.go") || !strings.Contains(out.String(), "4.0 KiB") {
		t.Fatalf("unexpected WriteAttachment output:\n%s", out.String())
	}

	out.Reset()
	if err := f.WriteAttachmentList(domain.PageResult[domain.Attachment]{Items: []domain.Attachment{att}, Page: 1, PerPage: 50, TotalItems: 1, TotalPages: 1}); err != nil {
		t.Fatalf("WriteAttachmentList: %v", err)
	}
	if !strings.Contains(out.String(), "[att_1] memory.go (4.0 KiB, text/plain)") {
		t.Fatalf("unexpected WriteAttachmentList output:\n%s", out.String())
	}

	out.Reset()
	if err := f.WriteDownloadResults([]domain.DownloadResult{{ID: "att_1", MemoryID: "m1", Filename: "memory.go", Path: "/tmp/memory.go", Size: 4096}}); err != nil {
		t.Fatalf("WriteDownloadResults: %v", err)
	}
	if !strings.Contains(out.String(), "downloaded memory.go (4.0 KiB) -> /tmp/memory.go") {
		t.Fatalf("unexpected WriteDownloadResults output:\n%s", out.String())
	}
}

func TestFormatterWriteSavedModes(t *testing.T) {
	att1 := domain.Attachment{ID: "att_1", MemoryID: "m1", Filename: "memory.go", Size: 4096, MimeType: "text/plain"}
	att2 := domain.Attachment{ID: "att_2", MemoryID: "m1", Filename: "notes.txt", Size: 128, MimeType: "text/plain"}
	memNoAtt := domain.Memory{
		ID:          "m1",
		ProjectSlug: "mia",
		Title:       "Saved Title",
		Content:     strPtr("secret long body"),
		Tags:        []string{"doc"},
		Updated:     "2026-12-22T10:00:00Z",
	}
	memOneAtt := memNoAtt
	memOneAtt.Attachments = []domain.Attachment{att1}
	memOneAtt.AttachmentCount = 1
	memTwoAtt := memNoAtt
	memTwoAtt.Attachments = []domain.Attachment{att1, att2}
	memTwoAtt.AttachmentCount = 2

	proj := domain.Project{
		ID:          "proj_1",
		Slug:        "alpha",
		Name:        "Alpha",
		Description: "Project desc",
		Updated:     "2026-12-22T10:00:00Z",
	}

	var out bytes.Buffer
	tf := NewFormatter(&out, &bytes.Buffer{}, false)
	jf := NewFormatter(&out, &bytes.Buffer{}, true)

	// WriteMemorySaved: compact add/update with 0, 1, 2 attachments.
	out.Reset()
	if err := tf.WriteMemorySaved(memNoAtt, "add", false); err != nil {
		t.Fatalf("WriteMemorySaved add: %v", err)
	}
	if out.String() != "saved memory m1\n" {
		t.Fatalf("got %q, want %q", out.String(), "saved memory m1\n")
	}

	out.Reset()
	if err := tf.WriteMemorySaved(memOneAtt, "add", false); err != nil {
		t.Fatalf("WriteMemorySaved add 1 att: %v", err)
	}
	if out.String() != "saved memory m1 (1 file)\n" {
		t.Fatalf("got %q, want %q", out.String(), "saved memory m1 (1 file)\n")
	}

	out.Reset()
	if err := tf.WriteMemorySaved(memTwoAtt, "add", false); err != nil {
		t.Fatalf("WriteMemorySaved add 2 att: %v", err)
	}
	if out.String() != "saved memory m1 (2 files)\n" {
		t.Fatalf("got %q, want %q", out.String(), "saved memory m1 (2 files)\n")
	}

	out.Reset()
	if err := tf.WriteMemorySaved(memTwoAtt, "update", false); err != nil {
		t.Fatalf("WriteMemorySaved update: %v", err)
	}
	if out.String() != "updated memory m1\n" {
		t.Fatalf("got %q, want %q", out.String(), "updated memory m1\n")
	}

	// WriteMemorySaved: full text.
	out.Reset()
	if err := tf.WriteMemorySaved(memNoAtt, "add", true); err != nil {
		t.Fatalf("WriteMemorySaved full: %v", err)
	}
	if !strings.Contains(out.String(), "# Saved Title") || !strings.Contains(out.String(), "---\nsecret long body") {
		t.Fatalf("unexpected full WriteMemorySaved output:\n%s", out.String())
	}

	// WriteMemorySaved: --json with full=false still emits full JSON with content.
	out.Reset()
	if err := jf.WriteMemorySaved(memNoAtt, "add", false); err != nil {
		t.Fatalf("WriteMemorySaved json: %v", err)
	}
	var parsedMem domain.Memory
	if err := json.Unmarshal(out.Bytes(), &parsedMem); err != nil {
		t.Fatalf("invalid memory JSON: %v", err)
	}
	if parsedMem.ID != "m1" || parsedMem.ContentValue() != "secret long body" {
		t.Fatalf("expected full memory JSON, got %+v", parsedMem)
	}

	// WriteAttachmentSaved: compact add/update, full text, JSON full even when full=false.
	out.Reset()
	if err := tf.WriteAttachmentSaved(att1, "add", false); err != nil {
		t.Fatalf("WriteAttachmentSaved add: %v", err)
	}
	if out.String() != "saved attachment att_1\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteAttachmentSaved(att1, "update", false); err != nil {
		t.Fatalf("WriteAttachmentSaved update: %v", err)
	}
	if out.String() != "updated attachment att_1\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteAttachmentSaved(att1, "add", true); err != nil {
		t.Fatalf("WriteAttachmentSaved full: %v", err)
	}
	if !strings.Contains(out.String(), "# memory.go") {
		t.Fatalf("unexpected full WriteAttachmentSaved:\n%s", out.String())
	}
	out.Reset()
	if err := jf.WriteAttachmentSaved(att1, "add", false); err != nil {
		t.Fatalf("WriteAttachmentSaved json: %v", err)
	}
	var parsedAtt domain.Attachment
	if err := json.Unmarshal(out.Bytes(), &parsedAtt); err != nil || parsedAtt.Filename != "memory.go" {
		t.Fatalf("expected full single attachment JSON, err=%v out=%s", err, out.String())
	}

	// WriteAttachmentsSaved: compact 0, 1, 2 items, full text, JSON array even when full=false.
	out.Reset()
	if err := tf.WriteAttachmentsSaved(nil, false); err != nil {
		t.Fatalf("WriteAttachmentsSaved empty: %v", err)
	}
	if out.String() != "No attachments.\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteAttachmentsSaved([]domain.Attachment{att1}, false); err != nil {
		t.Fatalf("WriteAttachmentsSaved 1: %v", err)
	}
	if out.String() != "saved attachment att_1\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteAttachmentsSaved([]domain.Attachment{att1, att2}, false); err != nil {
		t.Fatalf("WriteAttachmentsSaved 2: %v", err)
	}
	if out.String() != "saved 2 attachments (att_1, att_2)\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteAttachmentsSaved([]domain.Attachment{att1, att2}, true); err != nil {
		t.Fatalf("WriteAttachmentsSaved full: %v", err)
	}
	if !strings.Contains(out.String(), "memory.go") || !strings.Contains(out.String(), "notes.txt") {
		t.Fatalf("unexpected full WriteAttachmentsSaved:\n%s", out.String())
	}
	out.Reset()
	if err := jf.WriteAttachmentsSaved([]domain.Attachment{att1, att2}, false); err != nil {
		t.Fatalf("WriteAttachmentsSaved json: %v", err)
	}
	var parsedAtts []domain.Attachment
	if err := json.Unmarshal(out.Bytes(), &parsedAtts); err != nil || len(parsedAtts) != 2 {
		t.Fatalf("expected full attachment JSON array, err=%v out=%s", err, out.String())
	}

	// WriteProjectSaved: compact create/update, full text, JSON full even when full=false.
	out.Reset()
	if err := tf.WriteProjectSaved(proj, "create", false); err != nil {
		t.Fatalf("WriteProjectSaved create: %v", err)
	}
	if out.String() != "created project \"alpha\"\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteProjectSaved(proj, "update", false); err != nil {
		t.Fatalf("WriteProjectSaved update: %v", err)
	}
	if out.String() != "updated project \"alpha\"\n" {
		t.Fatalf("got %q", out.String())
	}
	out.Reset()
	if err := tf.WriteProjectSaved(proj, "create", true); err != nil {
		t.Fatalf("WriteProjectSaved full: %v", err)
	}
	if !strings.Contains(out.String(), "# alpha") || !strings.Contains(out.String(), "Project desc") {
		t.Fatalf("unexpected full WriteProjectSaved:\n%s", out.String())
	}
	out.Reset()
	if err := jf.WriteProjectSaved(proj, "create", false); err != nil {
		t.Fatalf("WriteProjectSaved json: %v", err)
	}
	var parsedProj domain.Project
	if err := json.Unmarshal(out.Bytes(), &parsedProj); err != nil || parsedProj.Description != "Project desc" {
		t.Fatalf("expected full project JSON, err=%v out=%s", err, out.String())
	}
}

func TestFormatterWriteConfigPath(t *testing.T) {
	var out bytes.Buffer
	tf := NewFormatter(&out, &bytes.Buffer{}, false)
	if err := tf.WriteConfigPath("/tmp/mia/config.yaml"); err != nil {
		t.Fatalf("WriteConfigPath text: %v", err)
	}
	if out.String() != "/tmp/mia/config.yaml\n" {
		t.Fatalf("got %q, want %q", out.String(), "/tmp/mia/config.yaml\n")
	}

	out.Reset()
	jf := NewFormatter(&out, &bytes.Buffer{}, true)
	if err := jf.WriteConfigPath("/tmp/mia/config.yaml"); err != nil {
		t.Fatalf("WriteConfigPath json: %v", err)
	}
	var parsed struct {
		ConfigPath string `json:"config_path"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid config path JSON %q: %v", out.String(), err)
	}
	if parsed.ConfigPath != "/tmp/mia/config.yaml" {
		t.Fatalf("parsed config_path = %q, want /tmp/mia/config.yaml", parsed.ConfigPath)
	}
}
