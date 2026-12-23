package pocketbase

import (
	"fmt"
	"strings"

	"github.com/henriquemanduca/mia/internal/domain"
)

// EscapeFilterValue escapes backslashes and single quotes for single-quoted PocketBase filter strings.
func EscapeFilterValue(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

// EscapeLikeFilterValue escapes a string for single-quoted PocketBase `~`/`!~` (LIKE)
// filter operands so that `\`, `%`, `_`, and `'` are matched literally as substrings.
func EscapeLikeFilterValue(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return EscapeFilterValue(s)
}

// TokenizeQuery splits a search string by whitespace while preserving "quoted phrases".
func TokenizeQuery(q string) []string {
	var tokens []string
	var buf strings.Builder
	inQuote := false

	flush := func() {
		if buf.Len() > 0 {
			tok := strings.TrimSpace(buf.String())
			if tok != "" {
				tokens = append(tokens, tok)
			}
			buf.Reset()
		}
	}

	for i := 0; i < len(q); i++ {
		ch := q[i]
		switch ch {
		case '"':
			if inQuote {
				flush()
				inQuote = false
			} else {
				flush()
				inQuote = true
			}
		case ' ', '\t', '\n', '\r':
			if inQuote {
				buf.WriteByte(ch)
			} else {
				flush()
			}
		default:
			buf.WriteByte(ch)
		}
	}
	flush()
	return tokens
}

// BuildMemoryFilter constructs a PocketBase filter expression for listing/searching memories.
func BuildMemoryFilter(projectID string, scope domain.ScopeKind, tags []string, query string) string {
	var clauses []string

	switch scope {
	case domain.ScopeProject:
		clauses = append(clauses, fmt.Sprintf("project = '%s'", EscapeFilterValue(projectID)))
	case domain.ScopeGlobal:
		clauses = append(clauses, "project = ''")
	case domain.ScopeProjectAndGlobal:
		clauses = append(clauses, fmt.Sprintf("(project = '%s' || project = '')", EscapeFilterValue(projectID)))
	case domain.ScopeAll:
		// No scope restriction.
	}

	for _, tag := range tags {
		// Tags are pre-validated to exclude quotes, backslashes, spaces, and %.
		// Inside single quotes in PocketBase filters, double quotes are literal.
		clauses = append(clauses, fmt.Sprintf(`tags ~ '"%s"'`, EscapeLikeFilterValue(tag)))
	}

	for _, tok := range TokenizeQuery(query) {
		esc := EscapeLikeFilterValue(tok)
		clauses = append(clauses, fmt.Sprintf(
			"(title ~ '%s' || content ~ '%s' || tags ~ '%s' || attachments_via_memory.filename ~ '%s' || attachments_via_memory.description ~ '%s' || attachments_via_memory.source_path ~ '%s')",
			esc, esc, esc, esc, esc, esc,
		))
	}

	return strings.Join(clauses, " && ")
}
