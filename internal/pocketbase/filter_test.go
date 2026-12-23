package pocketbase

import (
	"reflect"
	"testing"

	"github.com/henriquemanduca/mia/internal/domain"
)

func TestEscapeFilterValue(t *testing.T) {
	got := EscapeFilterValue(`O'Reilly \ path`)
	want := `O\'Reilly \\ path`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEscapeLikeFilterValue(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`plain`, `plain`},
		{`100%`, `100\\%`},
		{`a_b`, `a\\_b`},
		{`a_b%c`, `a\\_b\\%c`},
		{`foo\bar`, `foo\\\\bar`},
		{`foo\%bar`, `foo\\\\\\%bar`},
		{`O'Reilly`, `O\'Reilly`},
		{`foo\'bar`, `foo\\\\\'bar`},
	}
	for _, tc := range tests {
		if got := EscapeLikeFilterValue(tc.in); got != tc.want {
			t.Errorf("EscapeLikeFilterValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTokenizeQuery(t *testing.T) {
	got := TokenizeQuery(`  pocketbase "auth refresh"  jwt  `)
	want := []string{"pocketbase", "auth refresh", "jwt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got = TokenizeQuery(`"unclosed phrase`)
	want = []string{"unclosed phrase"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unclosed quote: got %v, want %v", got, want)
	}

	if got := TokenizeQuery("   \"\"  "); len(got) != 0 {
		t.Fatalf("expected empty tokens, got %v", got)
	}
}

func TestBuildMemoryFilter(t *testing.T) {
	got := BuildMemoryFilter("proj123", domain.ScopeProject, []string{"go", "adr"}, `auth "token refresh"`)
	want := `project = 'proj123' && tags ~ '"go"' && tags ~ '"adr"' && (title ~ 'auth' || content ~ 'auth' || tags ~ 'auth' || attachments_via_memory.filename ~ 'auth' || attachments_via_memory.description ~ 'auth' || attachments_via_memory.source_path ~ 'auth') && (title ~ 'token refresh' || content ~ 'token refresh' || tags ~ 'token refresh' || attachments_via_memory.filename ~ 'token refresh' || attachments_via_memory.description ~ 'token refresh' || attachments_via_memory.source_path ~ 'token refresh')`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	if g := BuildMemoryFilter("", domain.ScopeGlobal, nil, ""); g != "project = ''" {
		t.Fatalf("global filter = %q", g)
	}
	if pg := BuildMemoryFilter("p1", domain.ScopeProjectAndGlobal, nil, ""); pg != "(project = 'p1' || project = '')" {
		t.Fatalf("project+global filter = %q", pg)
	}
	if all := BuildMemoryFilter("", domain.ScopeAll, nil, ""); all != "" {
		t.Fatalf("all filter = %q, want empty", all)
	}
	if esc := BuildMemoryFilter("", domain.ScopeAll, nil, "O'Reilly"); esc != `(title ~ 'O\'Reilly' || content ~ 'O\'Reilly' || tags ~ 'O\'Reilly' || attachments_via_memory.filename ~ 'O\'Reilly' || attachments_via_memory.description ~ 'O\'Reilly' || attachments_via_memory.source_path ~ 'O\'Reilly')` {
		t.Fatalf("escaped query filter = %q", esc)
	}
	if like := BuildMemoryFilter("", domain.ScopeAll, []string{"my_tag"}, `100% a_b c\d`); like != `tags ~ '"my\\_tag"' && (title ~ '100\\%' || content ~ '100\\%' || tags ~ '100\\%' || attachments_via_memory.filename ~ '100\\%' || attachments_via_memory.description ~ '100\\%' || attachments_via_memory.source_path ~ '100\\%') && (title ~ 'a\\_b' || content ~ 'a\\_b' || tags ~ 'a\\_b' || attachments_via_memory.filename ~ 'a\\_b' || attachments_via_memory.description ~ 'a\\_b' || attachments_via_memory.source_path ~ 'a\\_b') && (title ~ 'c\\\\d' || content ~ 'c\\\\d' || tags ~ 'c\\\\d' || attachments_via_memory.filename ~ 'c\\\\d' || attachments_via_memory.description ~ 'c\\\\d' || attachments_via_memory.source_path ~ 'c\\\\d')` {
		t.Fatalf("like-escaped filter = %q", like)
	}
}
