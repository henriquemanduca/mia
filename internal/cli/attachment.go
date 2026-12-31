package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

type preparedAttachment struct {
	OriginalArg string
	AbsPath     string
	Filename    string
	SourcePath  string
	Description string
	Size        int64
	MimeType    string
}

func resolveLocalPath(cwd, rawPath string) string {
	if filepath.IsAbs(rawPath) {
		return filepath.Clean(rawPath)
	}
	return filepath.Join(cwd, rawPath)
}

// ResolveSourcePath computes the default relative source_path anchored at the nearest
// .mia.yaml directory (or cwd when none is found). Returns empty if the file lies outside.
func ResolveSourcePath(absFilePath, cwd string) string {
	absFile := filepath.Clean(absFilePath)
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		absCwd = filepath.Clean(cwd)
	}
	anchor := absCwd
	if _, foundPath, found, findErr := config.FindProjectFile(absCwd); findErr == nil && found && foundPath != "" {
		anchor = filepath.Dir(foundPath)
	}
	rel, err := filepath.Rel(anchor, absFile)
	if err != nil {
		return ""
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "." || relSlash == ".." || strings.HasPrefix(relSlash, "../") {
		return ""
	}
	return relSlash
}

func detectMimeType(filename string, sample []byte) string {
	if ext := filepath.Ext(filename); ext != "" {
		if raw := mime.TypeByExtension(ext); raw != "" {
			if mt, _, err := mime.ParseMediaType(raw); err == nil && mt != "" {
				return mt
			}
			return raw
		}
	}
	if len(sample) > 0 {
		raw := http.DetectContentType(sample)
		if mt, _, err := mime.ParseMediaType(raw); err == nil && mt != "" {
			return mt
		}
		if raw != "" {
			return raw
		}
	}
	return "application/octet-stream"
}

func prepareAttachments(
	cwd string,
	paths []string,
	nameOverride string,
	sourcePathOverride string,
	description string,
	nameSet bool,
	sourcePathSet bool,
) ([]preparedAttachment, error) {
	if len(paths) > 1 && (nameSet || sourcePathSet) {
		return nil, domain.NewUsageError("--name and --source-path can only be used when attaching a single file")
	}
	if err := domain.ValidateAttachmentDescription(description); err != nil {
		return nil, err
	}

	seenNames := make(map[string]struct{}, len(paths))
	out := make([]preparedAttachment, 0, len(paths))

	for _, rawPath := range paths {
		if strings.TrimSpace(rawPath) == "" {
			return nil, domain.NewUsageError("attachment path cannot be empty")
		}
		absPath := resolveLocalPath(cwd, rawPath)
		info, err := os.Stat(absPath)
		if err != nil {
			return nil, domain.NewUsageError(fmt.Sprintf("cannot access attachment %q: %v", rawPath, err))
		}
		if info.IsDir() {
			return nil, domain.NewUsageError(fmt.Sprintf("attachment path %q is a directory", rawPath), "pass a regular file path")
		}
		if err := domain.ValidateAttachmentSize(info.Size()); err != nil {
			return nil, fmt.Errorf("attachment %q: %w", rawPath, err)
		}

		f, err := os.Open(absPath)
		if err != nil {
			return nil, domain.NewUsageError(fmt.Sprintf("cannot open attachment %q: %v", rawPath, err))
		}
		var sampleBuf [512]byte
		n, readErr := io.ReadFull(f, sampleBuf[:])
		_ = f.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return nil, domain.NewUsageError(fmt.Sprintf("cannot read attachment %q: %v", rawPath, readErr))
		}

		filename := filepath.Base(absPath)
		if nameSet {
			filename = nameOverride
		}
		if err := domain.ValidateFilename(filename); err != nil {
			return nil, err
		}
		if _, dup := seenNames[filename]; dup {
			return nil, domain.NewUsageError(
				fmt.Sprintf("duplicate attachment filename %q in the same command", filename),
				"attach files separately with --name <unique-filename>",
			)
		}
		seenNames[filename] = struct{}{}

		srcPath := ResolveSourcePath(absPath, cwd)
		if sourcePathSet {
			srcPath = strings.ReplaceAll(sourcePathOverride, `\`, `/`)
		}
		if err := domain.ValidateSourcePath(srcPath); err != nil {
			return nil, err
		}

		out = append(out, preparedAttachment{
			OriginalArg: rawPath,
			AbsPath:     absPath,
			Filename:    filename,
			SourcePath:  srcPath,
			Description: description,
			Size:        info.Size(),
			MimeType:    detectMimeType(filename, sampleBuf[:n]),
		})
	}

	return out, nil
}

func uploadPreparedAttachment(
	ctx context.Context,
	client *pocketbase.Client,
	memoryID string,
	prep preparedAttachment,
	replace bool,
	updateDescription bool,
) (domain.Attachment, error) {
	f, err := os.Open(prep.AbsPath)
	if err != nil {
		return domain.Attachment{}, domain.NewUsageError(fmt.Sprintf("cannot open attachment %q: %v", prep.OriginalArg, err))
	}
	defer f.Close()

	input := pocketbase.UploadAttachmentInput{
		MemoryID:    memoryID,
		Filename:    prep.Filename,
		SourcePath:  prep.SourcePath,
		Description: prep.Description,
		MimeType:    prep.MimeType,
		Size:        prep.Size,
		Reader:      f,
	}

	if replace {
		existing, found, err := client.FindAttachmentByFilename(ctx, memoryID, prep.Filename)
		if err != nil {
			return domain.Attachment{}, err
		}
		if found {
			return client.ReplaceAttachment(ctx, existing.ID, input, updateDescription)
		}
	}
	return client.CreateAttachment(ctx, input)
}

func newAttachmentCmd(app *App, opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "attachment",
		Aliases: []string{"att", "file"},
		Short:   "Manage protected file attachments linked to memories",
	}
	cmd.AddCommand(
		newAttachmentAddCmd(app, opts),
		newAttachmentListCmd(app, opts),
		newAttachmentGetCmd(app, opts),
		newAttachmentUpdateCmd(app, opts),
		newAttachmentDeleteCmd(app, opts),
	)
	return cmd
}

func newAttachmentAddCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		name        string
		sourcePath  string
		description string
		replace     bool
		full        bool
	)

	cmd := &cobra.Command{
		Use:   "add <memory-id> <path>...",
		Short: "Upload one or more file attachments to a memory",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			memoryID := args[0]
			paths := args[1:]

			cwd, err := app.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}

			nameSet := cmd.Flags().Changed("name")
			sourcePathSet := cmd.Flags().Changed("source-path")
			descSet := cmd.Flags().Changed("description")

			prepared, err := prepareAttachments(cwd, paths, name, sourcePath, description, nameSet, sourcePathSet)
			if err != nil {
				return err
			}

			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			// Verify memory exists before uploading.
			if _, err := client.GetMemory(cmd.Context(), memoryID); err != nil {
				return err
			}

			uploaded := make([]domain.Attachment, 0, len(prepared))
			for _, prep := range prepared {
				att, err := uploadPreparedAttachment(cmd.Context(), client, memoryID, prep, replace, descSet)
				if err != nil {
					return err
				}
				uploaded = append(uploaded, att)
			}

			fullOutput := resolveWriteFull(cmd, full, resolved)
			if len(uploaded) == 1 {
				return app.formatter(opts).WriteAttachmentSaved(uploaded[0], "add", fullOutput)
			}
			return app.formatter(opts).WriteAttachmentsSaved(uploaded, fullOutput)
		},
	}

	f := cmd.Flags()
	f.StringVar(&name, "name", "", "Override stored attachment filename (single file only)")
	f.StringVar(&sourcePath, "source-path", "", "Override relative source_path metadata (single file only)")
	f.StringVar(&description, "description", "", "Optional short description for the attachment(s)")
	f.BoolVar(&replace, "replace", false, "Overwrite existing attachment with the same filename in place")
	f.BoolVar(&full, "full", false, "Print full attachment metadata after uploading (overrides write_output config)")
	return cmd
}

func newAttachmentListCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		page     int
		perPage  int
		sortExpr string
	)

	cmd := &cobra.Command{
		Use:   "list <memory-id>",
		Short: "List attachments linked to a memory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			memoryID := args[0]

			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			if _, err := client.GetMemory(cmd.Context(), memoryID); err != nil {
				return err
			}

			res, err := client.ListAttachments(cmd.Context(), pocketbase.ListAttachmentsOptions{
				MemoryID: memoryID,
				Page:     page,
				PerPage:  perPage,
				Sort:     sortExpr,
			})
			if err != nil {
				return err
			}
			return app.formatter(opts).WriteAttachmentList(res)
		},
	}

	f := cmd.Flags()
	f.IntVar(&page, "page", 1, "Page number")
	f.IntVar(&perPage, "per-page", 50, "Items per page")
	f.StringVar(&sortExpr, "sort", "created,id", "PocketBase sort expression")
	return cmd
}

func newAttachmentGetCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		memoryID string
		outPath  string
		toStdout bool
		force    bool
	)

	cmd := &cobra.Command{
		Use:   "get [<attachment-id>]",
		Short: "Download an attachment (or all attachments of a memory with --memory)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			hasID := len(args) == 1
			hasMem := strings.TrimSpace(memoryID) != ""
			outSet := cmd.Flags().Changed("output")

			if hasID == hasMem {
				return domain.NewUsageError(
					"specify either <attachment-id> or --memory <memory-id>",
					"example: mia attachment get <att_id> -o ./file  OR  mia attachment get --memory <mem_id> -o ./dir",
				)
			}
			if toStdout && (hasMem || outSet || force || opts.JSON) {
				return domain.NewUsageError("--stdout cannot be combined with --memory, --output, --force, or --json")
			}

			cwd, err := app.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}

			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			if hasID {
				att, err := client.GetAttachment(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if toStdout {
					return client.DownloadAttachment(cmd.Context(), att, "", app.Out)
				}
				if err := domain.ValidateFilename(att.Filename); err != nil {
					return err
				}

				target, err := resolveSingleDownloadPath(cwd, outPath, outSet, att.Filename)
				if err != nil {
					return err
				}
				if !force {
					if _, statErr := os.Stat(target); statErr == nil {
						return domain.NewConflictError(
							fmt.Sprintf("destination file %q already exists", target),
							"pass --force to overwrite it or choose another path with -o",
						)
					}
				}
				if err := downloadToFileAtomic(cmd.Context(), client, att, "", target); err != nil {
					return err
				}
				return app.formatter(opts).WriteDownloadResult(domain.DownloadResult{
					ID:       att.ID,
					MemoryID: att.MemoryID,
					Filename: att.Filename,
					Path:     target,
					Size:     att.Size,
					MimeType: att.MimeType,
				})
			}

			// Batch mode: --memory <mem_id>
			if _, err := client.GetMemory(cmd.Context(), memoryID); err != nil {
				return err
			}

			targetDir := cwd
			if outSet {
				targetDir = resolveLocalPath(cwd, outPath)
			}
			if info, statErr := os.Stat(targetDir); statErr == nil && !info.IsDir() {
				return domain.NewUsageError(fmt.Sprintf("destination %q is not a directory", targetDir))
			}

			attachments, err := client.ListAllMemoryAttachments(cmd.Context(), memoryID)
			if err != nil {
				return err
			}
			if len(attachments) == 0 {
				return app.formatter(opts).WriteDownloadResults(nil)
			}

			// Pre-validate every filename and check for overwrites before downloading anything.
			targets := make([]string, len(attachments))
			for i, att := range attachments {
				if err := domain.ValidateFilename(att.Filename); err != nil {
					return err
				}
				dest := filepath.Join(targetDir, att.Filename)
				if !force {
					if _, statErr := os.Stat(dest); statErr == nil {
						return domain.NewConflictError(
							fmt.Sprintf("destination file %q already exists", dest),
							"pass --force to overwrite existing files",
						)
					}
				}
				targets[i] = dest
			}

			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				return fmt.Errorf("create destination directory %q: %w", targetDir, err)
			}

			fileToken, err := client.GetFileToken(cmd.Context())
			if err != nil {
				return err
			}

			results := make([]domain.DownloadResult, 0, len(attachments))
			for i, att := range attachments {
				if err := downloadToFileAtomic(cmd.Context(), client, att, fileToken, targets[i]); err != nil {
					return err
				}
				results = append(results, domain.DownloadResult{
					ID:       att.ID,
					MemoryID: att.MemoryID,
					Filename: att.Filename,
					Path:     targets[i],
					Size:     att.Size,
					MimeType: att.MimeType,
				})
			}
			return app.formatter(opts).WriteDownloadResults(results)
		},
	}

	f := cmd.Flags()
	f.StringVar(&memoryID, "memory", "", "Download all attachments belonging to this memory ID")
	f.StringVarP(&outPath, "output", "o", "", "Destination file path or directory (defaults to current directory)")
	f.BoolVar(&toStdout, "stdout", false, "Write raw attachment bytes to stdout (single attachment only)")
	f.BoolVar(&force, "force", false, "Overwrite existing destination file(s)")
	return cmd
}

func resolveSingleDownloadPath(cwd, outPath string, outSet bool, filename string) (string, error) {
	if !outSet || strings.TrimSpace(outPath) == "" {
		return filepath.Join(cwd, filename), nil
	}
	endsWithSep := strings.HasSuffix(outPath, "/") || strings.HasSuffix(outPath, `\`)
	resolved := resolveLocalPath(cwd, outPath)
	if endsWithSep {
		if err := os.MkdirAll(resolved, 0o755); err != nil {
			return "", fmt.Errorf("create destination directory %q: %w", resolved, err)
		}
		return filepath.Join(resolved, filename), nil
	}
	if info, err := os.Stat(resolved); err == nil && info.IsDir() {
		return filepath.Join(resolved, filename), nil
	}
	parent := filepath.Dir(resolved)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return "", domain.NewUsageError(fmt.Sprintf("destination directory %q does not exist", parent))
	}
	return resolved, nil
}

func downloadToFileAtomic(ctx context.Context, client *pocketbase.Client, att domain.Attachment, fileToken, targetPath string) error {
	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".mia-dl-*")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	if err := client.DownloadAttachment(ctx, att, fileToken, tmpFile); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Chmod(0o644); err != nil {
		cleanup()
		return fmt.Errorf("chmod downloaded file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close downloaded file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("move downloaded file to %q: %w", targetPath, err)
	}
	return nil
}

func newAttachmentUpdateCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		name        string
		sourcePath  string
		description string
		full        bool
	)

	cmd := &cobra.Command{
		Use:   "update <attachment-id>",
		Short: "Update attachment metadata without re-uploading the file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			var patch pocketbase.AttachmentPatch

			if cmd.Flags().Changed("name") {
				if err := domain.ValidateFilename(name); err != nil {
					return err
				}
				v := name
				patch.Filename = &v
			}
			if cmd.Flags().Changed("source-path") {
				v := strings.ReplaceAll(sourcePath, `\`, `/`)
				if err := domain.ValidateSourcePath(v); err != nil {
					return err
				}
				patch.SourcePath = &v
			}
			if cmd.Flags().Changed("description") {
				if err := domain.ValidateAttachmentDescription(description); err != nil {
					return err
				}
				v := description
				patch.Description = &v
			}

			if patch.Filename == nil && patch.SourcePath == nil && patch.Description == nil {
				return domain.NewUsageError(
					"no fields specified to update",
					"pass one or more of --name, --source-path, or --description",
				)
			}

			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			updated, err := client.UpdateAttachment(cmd.Context(), id, patch)
			if err != nil {
				return err
			}
			fullOutput := resolveWriteFull(cmd, full, resolved)
			return app.formatter(opts).WriteAttachmentSaved(updated, "update", fullOutput)
		},
	}

	f := cmd.Flags()
	f.StringVar(&name, "name", "", "New stored attachment filename")
	f.StringVar(&sourcePath, "source-path", "", "New relative source_path metadata")
	f.StringVar(&description, "description", "", "New short description")
	f.BoolVar(&full, "full", false, "Print full attachment metadata after updating (overrides write_output config)")
	return cmd
}

func newAttachmentDeleteCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <attachment-id>...",
		Short: "Permanently delete one or more attachments by ID",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			if err := client.DeleteAttachments(cmd.Context(), args); err != nil {
				return err
			}
			msg := fmt.Sprintf("deleted %d attachment(s)", len(args))
			singleID := ""
			if len(args) == 1 {
				msg = fmt.Sprintf("deleted attachment %s", args[0])
				singleID = args[0]
			}
			return app.formatter(opts).WriteAction("delete", "attachment", singleID, msg)
		},
	}
}
