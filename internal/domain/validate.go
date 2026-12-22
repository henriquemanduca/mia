package domain

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// MaxSlugLength is the maximum allowed length for a project slug.
	MaxSlugLength = 64
	// MaxTagLength is the maximum allowed length for a single tag.
	MaxTagLength = 64
	// MaxTitleRunes is the maximum allowed length for a memory title.
	MaxTitleRunes = 255
	// MaxNameRunes is the maximum allowed length for a project name.
	MaxNameRunes = 120
	// MaxDescriptionRunes is the maximum allowed length for a project description.
	MaxDescriptionRunes = 1000
	// MaxContentBytes is the maximum allowed UTF-8 byte length for memory content (1 MiB).
	MaxContentBytes = 1048576
	// MaxAttachmentBytes is the maximum allowed size for a single uploaded attachment (25 MiB).
	MaxAttachmentBytes = 26214400
	// MaxFilenameRunes is the maximum allowed length for an attachment basename.
	MaxFilenameRunes = 255
	// MaxSourcePathRunes is the maximum allowed length for an attachment relative source path.
	MaxSourcePathRunes = 1024
	// MaxAttachmentDescriptionRunes is the maximum allowed length for an attachment description.
	MaxAttachmentDescriptionRunes = 500
)

var (
	slugRegex = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	tagRegex  = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*$`)
)

// ValidateSlug checks that slug conforms to the PocketBase schema pattern.
func ValidateSlug(slug string) error {
	if slug == "" {
		return NewUsageError("project slug cannot be empty", "use lowercase letters, digits, and single hyphens (e.g. my-app)")
	}
	if len(slug) > MaxSlugLength {
		return NewUsageError(fmt.Sprintf("project slug exceeds %d characters", MaxSlugLength))
	}
	if !slugRegex.MatchString(slug) {
		return NewUsageError(
			fmt.Sprintf("invalid project slug %q", slug),
			"use lowercase alphanumeric characters separated by single hyphens (^[a-z0-9]+(?:-[a-z0-9]+)*$)",
		)
	}
	return nil
}

// ValidateTitle checks that a memory title is non-empty after trimming and within limits.
func ValidateTitle(title string) error {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return NewUsageError("memory title cannot be empty", "pass --title with a short descriptive title")
	}
	if utf8.RuneCountInString(trimmed) > MaxTitleRunes {
		return NewUsageError(fmt.Sprintf("memory title exceeds %d characters", MaxTitleRunes))
	}
	return nil
}

// ValidateContent checks that memory content is non-empty and within the 1 MiB limit.
func ValidateContent(content string) error {
	if content == "" {
		return NewUsageError("memory content cannot be empty", "provide --content, --file <path>, or pipe content on stdin")
	}
	if len(content) > MaxContentBytes {
		return NewUsageError(fmt.Sprintf("memory content exceeds %d bytes (1 MiB)", MaxContentBytes))
	}
	return nil
}

// ValidateProjectName checks optional project display name length.
func ValidateProjectName(name string) error {
	if utf8.RuneCountInString(name) > MaxNameRunes {
		return NewUsageError(fmt.Sprintf("project name exceeds %d characters", MaxNameRunes))
	}
	return nil
}

// ValidateProjectDescription checks optional project description length.
func ValidateProjectDescription(desc string) error {
	if utf8.RuneCountInString(desc) > MaxDescriptionRunes {
		return NewUsageError(fmt.Sprintf("project description exceeds %d characters", MaxDescriptionRunes))
	}
	return nil
}

// ValidateFilename checks that an attachment filename is a safe, non-empty basename.
func ValidateFilename(name string) error {
	if name == "" || strings.TrimSpace(name) == "" {
		return NewUsageError("attachment filename cannot be empty", "pass --name with a valid basename")
	}
	if name != strings.TrimSpace(name) {
		return NewUsageError(fmt.Sprintf("invalid attachment filename %q: leading or trailing whitespace is not allowed", name))
	}
	if name == "." || name == ".." {
		return NewUsageError(fmt.Sprintf("invalid attachment filename %q", name))
	}
	if strings.ContainsAny(name, `/\`) {
		return NewUsageError(fmt.Sprintf("invalid attachment filename %q: path separators are not allowed", name), "use a basename without '/' or '\\'")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return NewUsageError(fmt.Sprintf("invalid attachment filename %q: control characters are not allowed", name))
		}
	}
	if utf8.RuneCountInString(name) > MaxFilenameRunes {
		return NewUsageError(fmt.Sprintf("attachment filename exceeds %d characters", MaxFilenameRunes))
	}
	return nil
}

// ValidateSourcePath checks that an optional attachment source_path is relative and free of traversal segments.
func ValidateSourcePath(p string) error {
	if p == "" {
		return nil
	}
	norm := strings.ReplaceAll(p, `\`, `/`)
	for _, r := range norm {
		if r < 0x20 || r == 0x7f {
			return NewUsageError(fmt.Sprintf("invalid source path %q: control characters are not allowed", p))
		}
	}
	if strings.HasPrefix(norm, "/") {
		return NewUsageError(fmt.Sprintf("invalid source path %q: must be relative", p), "omit leading '/' or let mia compute it relative to .mia.yaml")
	}
	if norm == ".." || strings.HasPrefix(norm, "../") || strings.Contains(norm, "/../") || strings.HasSuffix(norm, "/..") {
		return NewUsageError(fmt.Sprintf("invalid source path %q: parent traversal ('..') is not allowed", p))
	}
	if utf8.RuneCountInString(norm) > MaxSourcePathRunes {
		return NewUsageError(fmt.Sprintf("source path exceeds %d characters", MaxSourcePathRunes))
	}
	return nil
}

// ValidateAttachmentDescription checks optional attachment description length.
func ValidateAttachmentDescription(desc string) error {
	if utf8.RuneCountInString(desc) > MaxAttachmentDescriptionRunes {
		return NewUsageError(fmt.Sprintf("attachment description exceeds %d characters", MaxAttachmentDescriptionRunes))
	}
	return nil
}

// ValidateAttachmentSize checks that an attachment file size is between 0 and MaxAttachmentBytes (25 MiB).
func ValidateAttachmentSize(size int64) error {
	if size < 0 {
		return NewUsageError("attachment size cannot be negative")
	}
	if size > MaxAttachmentBytes {
		return NewUsageError(
			fmt.Sprintf("attachment size %d bytes exceeds maximum %d bytes (25 MiB)", size, MaxAttachmentBytes),
			"max allowed file size per attachment is 25 MiB",
		)
	}
	return nil
}

// NormalizeAndValidateTags splits comma-separated inputs, trims, lowercases,
// deduplicates preserving order, and validates every tag against tagRegex.
func NormalizeAndValidateTags(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))

	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			tag := strings.ToLower(strings.TrimSpace(part))
			if tag == "" {
				continue
			}
			if len(tag) > MaxTagLength {
				return nil, NewUsageError(fmt.Sprintf("tag %q exceeds %d characters", tag, MaxTagLength))
			}
			if !tagRegex.MatchString(tag) {
				return nil, NewUsageError(
					fmt.Sprintf("invalid tag %q", tag),
					"tags must start with a-z or 0-9 and contain only a-z, 0-9, '.', '_', ':', '/', or '-'",
				)
			}
			if _, exists := seen[tag]; exists {
				continue
			}
			seen[tag] = struct{}{}
			out = append(out, tag)
		}
	}

	return out, nil
}
