package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestValidateSlug(t *testing.T) {
	valid := []string{"a", "mia", "my-app", "api-v2", "123", "foo-bar-baz-1"}
	for _, s := range valid {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) unexpected error: %v", s, err)
		}
	}

	invalid := []string{
		"",
		"My-App",
		"-leading",
		"trailing-",
		"double--hyphen",
		"has space",
		"under_score",
		"slash/slug",
		strings.Repeat("a", MaxSlugLength+1),
	}
	for _, s := range invalid {
		err := ValidateSlug(s)
		if err == nil {
			t.Errorf("ValidateSlug(%q) expected error, got nil", s)
			continue
		}
		if ExitCodeOf(err) != ExitUsage {
			t.Errorf("ValidateSlug(%q) exit code = %d, want %d", s, ExitCodeOf(err), ExitUsage)
		}
	}
}

func TestValidateTitle(t *testing.T) {
	if err := ValidateTitle("Valid Title"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateTitle("   "); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for blank title, got %v", err)
	}
	if err := ValidateTitle(strings.Repeat("x", MaxTitleRunes+1)); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for oversized title, got %v", err)
	}
}

func TestValidateContent(t *testing.T) {
	if err := ValidateContent("hello world"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateContent(""); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for empty content, got %v", err)
	}
	if err := ValidateContent(strings.Repeat("a", MaxContentBytes)); err != nil {
		t.Fatalf("exact max size should be valid, got %v", err)
	}
	if err := ValidateContent(strings.Repeat("a", MaxContentBytes+1)); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for oversized content, got %v", err)
	}
}

func TestNormalizeAndValidateTags(t *testing.T) {
	got, err := NormalizeAndValidateTags([]string{"Go, CLI", " go ", "arch/adr:1", "v0.23_pb", "", "cli"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"go", "cli", "arch/adr:1", "v0.23_pb"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	invalid := [][]string{
		{"bad tag"},
		{`bad"quote`},
		{`bad'quote`},
		{`bad\slash`},
		{"bad%wildcard"},
		{"-starts-with-hyphen"},
		{strings.Repeat("a", MaxTagLength+1)},
	}
	for _, raw := range invalid {
		if _, err := NormalizeAndValidateTags(raw); err == nil || ExitCodeOf(err) != ExitUsage {
			t.Errorf("NormalizeAndValidateTags(%v) expected usage error, got %v", raw, err)
		}
	}
}

func TestValidateFilename(t *testing.T) {
	valid := []string{"notes.md", "memory.go", "my file (v2).pdf", "Makefile", "a"}
	for _, name := range valid {
		if err := ValidateFilename(name); err != nil {
			t.Errorf("ValidateFilename(%q) unexpected error: %v", name, err)
		}
	}
	invalid := []string{
		"",
		"   ",
		" leading.txt",
		"trailing.txt ",
		".",
		"..",
		"dir/file.txt",
		`dir\file.txt`,
		"bad\x00name.txt",
		"bad\nname.txt",
		strings.Repeat("a", MaxFilenameRunes+1),
	}
	for _, name := range invalid {
		if err := ValidateFilename(name); err == nil || ExitCodeOf(err) != ExitUsage {
			t.Errorf("ValidateFilename(%q) expected usage error, got %v", name, err)
		}
	}
}

func TestValidateSourcePath(t *testing.T) {
	valid := []string{"", "file.go", "internal/cli/memory.go", `internal\cli\memory.go`, "a/b/c..d.txt"}
	for _, p := range valid {
		if err := ValidateSourcePath(p); err != nil {
			t.Errorf("ValidateSourcePath(%q) unexpected error: %v", p, err)
		}
	}
	invalid := []string{
		"/etc/passwd",
		"..",
		"../secret.txt",
		"a/../b.txt",
		"a/b/..",
		"bad\x00path",
		"bad\tpath",
		strings.Repeat("a", MaxSourcePathRunes+1),
	}
	for _, p := range invalid {
		if err := ValidateSourcePath(p); err == nil || ExitCodeOf(err) != ExitUsage {
			t.Errorf("ValidateSourcePath(%q) expected usage error, got %v", p, err)
		}
	}
}

func TestValidateAttachmentDescriptionAndSize(t *testing.T) {
	if err := ValidateAttachmentDescription(""); err != nil {
		t.Fatalf("empty description should be valid: %v", err)
	}
	if err := ValidateAttachmentDescription(strings.Repeat("x", MaxAttachmentDescriptionRunes)); err != nil {
		t.Fatalf("max description should be valid: %v", err)
	}
	if err := ValidateAttachmentDescription(strings.Repeat("x", MaxAttachmentDescriptionRunes+1)); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for oversized description, got %v", err)
	}

	if err := ValidateAttachmentSize(0); err != nil {
		t.Fatalf("0-byte attachment should be valid: %v", err)
	}
	if err := ValidateAttachmentSize(MaxAttachmentBytes); err != nil {
		t.Fatalf("exact max size should be valid: %v", err)
	}
	if err := ValidateAttachmentSize(-1); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for negative size, got %v", err)
	}
	if err := ValidateAttachmentSize(MaxAttachmentBytes + 1); err == nil || ExitCodeOf(err) != ExitUsage {
		t.Fatalf("expected usage error for oversized attachment, got %v", err)
	}
}

func TestExitCodeOf(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, ExitOK},
		{errors.New("plain"), ExitError},
		{NewUsageError("u"), ExitUsage},
		{NewAuthError("a"), ExitAuth},
		{NewNotFoundError("n"), ExitNotFound},
		{NewConflictError("c"), ExitConflict},
		{NewNetworkError("net", errors.New("boom")), ExitNetwork},
	}
	for _, tc := range cases {
		if got := ExitCodeOf(tc.err); got != tc.want {
			t.Errorf("ExitCodeOf(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}
