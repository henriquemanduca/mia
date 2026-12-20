package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/henrique/mia/internal/domain"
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
