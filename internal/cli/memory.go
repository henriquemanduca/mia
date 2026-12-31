package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquemanduca/mia/internal/config"
	"github.com/henriquemanduca/mia/internal/domain"
	"github.com/henriquemanduca/mia/internal/output"
	"github.com/henriquemanduca/mia/internal/pocketbase"
)

func newAddCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		title       string
		content     string
		file        string
		tagsRaw     []string
		attachPaths []string
		project     string
		global      bool
		full        bool
	)

	cmd := &cobra.Command{
		Use:   "add",
		Short: "Save a new plain-text memory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cwd, err := app.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}
			scope, err := config.ResolveWriteScope(project, global, app.LookupEnv, cwd)
			if err != nil {
				return err
			}
			if err := domain.ValidateTitle(title); err != nil {
				return err
			}
			tags, err := domain.NormalizeAndValidateTags(tagsRaw)
			if err != nil {
				return err
			}
			body, err := ReadContentForAdd(
				content,
				file,
				cmd.Flags().Changed("content"),
				cmd.Flags().Changed("file"),
				app.In,
				app.IsStdinTTY(),
			)
			if err != nil {
				return err
			}
			if err := domain.ValidateContent(body); err != nil {
				return err
			}

			var prepared []preparedAttachment
			if len(attachPaths) > 0 {
				prepared, err = prepareAttachments(cwd, attachPaths, "", "", "", false, false)
				if err != nil {
					return err
				}
			}

			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			projectID := ""
			if scope.Kind == domain.ScopeProject {
				proj, err := client.GetProjectBySlug(cmd.Context(), scope.ProjectSlug)
				if err != nil {
					return err
				}
				projectID = proj.ID
			}

			mem, err := client.CreateMemory(cmd.Context(), pocketbase.CreateMemoryInput{
				ProjectID: projectID,
				Title:     strings.TrimSpace(title),
				Content:   body,
				Tags:      tags,
			})
			if err != nil {
				return err
			}

			if len(prepared) > 0 {
				uploaded := make([]domain.Attachment, 0, len(prepared))
				for _, prep := range prepared {
					att, err := uploadPreparedAttachment(cmd.Context(), client, mem.ID, prep, false, false)
					if err != nil {
						hint := fmt.Sprintf("retry with: mia attachment add %s %s", mem.ID, prep.OriginalArg)
						msg := fmt.Sprintf("memory %s was created, but failed to attach %q: %v", mem.ID, prep.Filename, err)
						if appErr, ok := domain.AsAppError(err); ok {
							return &domain.AppError{
								ExitCode: appErr.ExitCode,
								Code:     appErr.Code,
								Message:  msg,
								Hint:     hint,
								Err:      err,
							}
						}
						return &domain.AppError{
							ExitCode: domain.ExitCodeOf(err),
							Code:     "attachment_upload_failed",
							Message:  msg,
							Hint:     hint,
							Err:      err,
						}
					}
					uploaded = append(uploaded, att)
				}
				mem.Attachments = uploaded
				mem.AttachmentCount = len(uploaded)
			}

			fullOutput := resolveWriteFull(cmd, full, resolved)
			return app.formatter(opts).WriteMemorySaved(mem, "add", fullOutput)
		},
	}

	f := cmd.Flags()
	f.StringVar(&title, "title", "", "Memory title (required)")
	f.StringVar(&content, "content", "", "Memory content as plain text")
	f.StringVar(&file, "file", "", "Read memory content from file path (or '-' for stdin)")
	f.StringSliceVar(&tagsRaw, "tag", nil, "Tag (repeatable or comma-separated)")
	f.StringArrayVar(&attachPaths, "attach", nil, "Attach file(s) to the new memory (repeatable)")
	f.StringVarP(&project, "project", "p", "", "Target project slug")
	f.BoolVar(&global, "global", false, "Store as a global memory (no project)")
	f.BoolVar(&full, "full", false, "Print full memory record after saving (overrides write_output config)")
	return cmd
}

func newGetCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var raw bool

	cmd := &cobra.Command{
		Use:   "get <id>...",
		Short: "Fetch full memory record(s) by ID",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if raw && len(args) > 1 {
				return domain.NewUsageError("--raw supports only a single memory ID")
			}

			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			if len(args) == 1 {
				mem, err := client.GetMemory(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				return app.formatter(opts).WriteMemory(mem, raw)
			}

			items, err := client.GetMemories(cmd.Context(), args)
			if err != nil {
				return err
			}
			return app.formatter(opts).WriteMemoriesDetail(items)
		},
	}

	cmd.Flags().BoolVar(&raw, "raw", false, "Output raw memory content only (single ID)")
	return cmd
}

func newListCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return newMemoryQueryCmd(app, opts, "list", "List memories (metadata only by default)", false)
}

func newSearchCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return newMemoryQueryCmd(app, opts, "search <query>", "Search memories by text (metadata only by default)", true)
}

func newMemoryQueryCmd(app *App, opts *GlobalOptions, use, short string, requireQuery bool) *cobra.Command {
	var (
		project       string
		global        bool
		includeGlobal bool
		all           bool
		tagsRaw       []string
		limit         int
		page          int
		sortExpr      string
		snippet       bool
		full          bool
	)

	argsRule := cobra.NoArgs
	if requireQuery {
		argsRule = cobra.ExactArgs(1)
	}

	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  argsRule,
		RunE: func(cmd *cobra.Command, args []string) error {
			if snippet && full {
				return domain.NewUsageError("--snippet and --full cannot be used together")
			}

			cwd, err := app.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}
			scope, err := config.ResolveReadScope(project, global, includeGlobal, all, app.LookupEnv, cwd)
			if err != nil {
				return err
			}
			tags, err := domain.NormalizeAndValidateTags(tagsRaw)
			if err != nil {
				return err
			}
			query := ""
			if requireQuery {
				query = strings.TrimSpace(args[0])
				if query == "" {
					return domain.NewUsageError("search query cannot be empty")
				}
			}

			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}

			res, err := client.ListMemories(cmd.Context(), pocketbase.ListMemoriesOptions{
				Scope:          scope,
				Tags:           tags,
				Query:          query,
				Page:           page,
				PerPage:        limit,
				Sort:           sortExpr,
				IncludeContent: snippet || full,
			})
			if err != nil {
				return err
			}

			if snippet {
				for i := range res.Items {
					res.Items[i].Snippet = output.ExtractSnippet(res.Items[i].ContentValue(), query, output.DefaultSnippetMaxLen)
					// Keep wire/JSON lean when user requested --snippet (not --full).
					res.Items[i].Content = nil
					res.Items[i].Attachments = nil
				}
			}

			return app.formatter(opts).WriteMemoryList(res, full, snippet)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&project, "project", "p", "", "Target project slug")
	f.BoolVar(&global, "global", false, "Query global memories only")
	f.BoolVar(&includeGlobal, "include-global", false, "Include global memories alongside active project")
	f.BoolVar(&all, "all", false, "Query memories across all projects and global")
	f.StringSliceVar(&tagsRaw, "tag", nil, "Filter by tag (repeatable or comma-separated)")
	f.IntVar(&limit, "limit", 20, "Items per page")
	f.IntVar(&page, "page", 1, "Page number")
	f.StringVar(&sortExpr, "sort", "-updated", "PocketBase sort expression")
	f.BoolVar(&snippet, "snippet", false, "Include a ~160-character excerpt for each memory")
	f.BoolVar(&full, "full", false, "Include full content for each memory")
	return cmd
}

func newUpdateCmd(app *App, opts *GlobalOptions) *cobra.Command {
	var (
		title        string
		content      string
		file         string
		contentStdin bool
		tagsRaw      string
		addTagsRaw   []string
		remTagsRaw   []string
		attachPaths  []string
		replace      bool
		project      string
		global       bool
		full         bool
	)

	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Update an existing memory in place",
		Long:  "Updates only the fields specified by flags. Never auto-reads stdin; pass --file - or --content-stdin to replace content from stdin.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			if global && cmd.Flags().Changed("project") {
				return domain.NewUsageError("--project and --global cannot be used together")
			}
			if replace && len(attachPaths) == 0 {
				return domain.NewUsageError("--replace requires --attach")
			}

			tagsSet := cmd.Flags().Changed("tags")
			if tagsSet && (len(addTagsRaw) > 0 || len(remTagsRaw) > 0) {
				return domain.NewUsageError("--tags cannot be combined with --add-tag or --remove-tag")
			}

			var patch pocketbase.MemoryPatch
			if cmd.Flags().Changed("title") {
				trimmed := strings.TrimSpace(title)
				if err := domain.ValidateTitle(trimmed); err != nil {
					return err
				}
				patch.Title = &trimmed
			}

			contentPtr, err := ReadContentForUpdate(
				content,
				file,
				cmd.Flags().Changed("content"),
				cmd.Flags().Changed("file"),
				contentStdin,
				app.In,
			)
			if err != nil {
				return err
			}
			patch.Content = contentPtr

			if tagsSet {
				normalized, err := domain.NormalizeAndValidateTags([]string{tagsRaw})
				if err != nil {
					return err
				}
				patch.Tags = &normalized
			}

			var prepared []preparedAttachment
			if len(attachPaths) > 0 {
				cwd, err := app.Getwd()
				if err != nil {
					return fmt.Errorf("get working directory: %w", err)
				}
				prepared, err = prepareAttachments(cwd, attachPaths, "", "", "", false, false)
				if err != nil {
					return err
				}
			}

			hasTagDelta := len(addTagsRaw) > 0 || len(remTagsRaw) > 0
			hasMove := global || cmd.Flags().Changed("project")
			hasAttach := len(prepared) > 0

			if patch.Title == nil && patch.Content == nil && patch.Tags == nil && !hasTagDelta && !hasMove && !hasAttach {
				return domain.NewUsageError(
					"no fields specified to update",
					"pass one or more of --title, --content, --file, --content-stdin, --tags, --add-tag, --remove-tag, --attach, --project, or --global",
				)
			}

			client, resolved, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			fullOutput := resolveWriteFull(cmd, full, resolved)

			if hasTagDelta {
				addTags, err := domain.NormalizeAndValidateTags(addTagsRaw)
				if err != nil {
					return err
				}
				remTags, err := domain.NormalizeAndValidateTags(remTagsRaw)
				if err != nil {
					return err
				}
				existing, err := client.GetMemory(cmd.Context(), id)
				if err != nil {
					return err
				}
				merged := mergeTags(existing.Tags, addTags, remTags)
				patch.Tags = &merged
			}

			if global {
				empty := ""
				patch.ProjectID = &empty
			} else if cmd.Flags().Changed("project") {
				if err := domain.ValidateSlug(project); err != nil {
					return err
				}
				proj, err := client.GetProjectBySlug(cmd.Context(), project)
				if err != nil {
					return err
				}
				projID := proj.ID
				patch.ProjectID = &projID
			}

			var updated domain.Memory
			if patch.Title != nil || patch.Content != nil || patch.Tags != nil || patch.ProjectID != nil {
				updated, err = client.UpdateMemory(cmd.Context(), id, patch)
				if err != nil {
					return err
				}
			} else {
				// Attachment-only update: verify memory exists before uploading.
				updated, err = client.GetMemory(cmd.Context(), id)
				if err != nil {
					return err
				}
			}

			if hasAttach {
				for _, prep := range prepared {
					if _, err := uploadPreparedAttachment(cmd.Context(), client, id, prep, replace, false); err != nil {
						return err
					}
				}
				if opts.JSON || fullOutput {
					updated, err = client.GetMemory(cmd.Context(), id)
					if err != nil {
						return err
					}
				}
			}

			return app.formatter(opts).WriteMemorySaved(updated, "update", fullOutput)
		},
	}

	f := cmd.Flags()
	f.StringVar(&title, "title", "", "New memory title")
	f.StringVar(&content, "content", "", "New memory content")
	f.StringVar(&file, "file", "", "Read new content from file path (or '-' for stdin)")
	f.BoolVar(&contentStdin, "content-stdin", false, "Read new content explicitly from stdin")
	f.StringVar(&tagsRaw, "tags", "", "Replace all tags (comma-separated)")
	f.StringSliceVar(&addTagsRaw, "add-tag", nil, "Add tag(s) (repeatable or comma-separated)")
	f.StringSliceVar(&remTagsRaw, "remove-tag", nil, "Remove tag(s) (repeatable or comma-separated)")
	f.StringArrayVar(&attachPaths, "attach", nil, "Attach file(s) to the memory (repeatable)")
	f.BoolVar(&replace, "replace", false, "Overwrite existing attachment with the same filename in place (with --attach)")
	f.StringVarP(&project, "project", "p", "", "Move memory to another project slug")
	f.BoolVar(&global, "global", false, "Move memory to global scope (no project)")
	f.BoolVar(&full, "full", false, "Print full memory record after updating (overrides write_output config)")
	return cmd
}

func newDeleteCmd(app *App, opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>...",
		Short: "Permanently delete one or more memories by ID",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := app.newAuthenticatedClient(cmd.Context(), opts)
			if err != nil {
				return err
			}
			if err := client.DeleteMemories(cmd.Context(), args); err != nil {
				return err
			}
			msg := fmt.Sprintf("deleted %d memor(ies)", len(args))
			singleID := ""
			if len(args) == 1 {
				msg = fmt.Sprintf("deleted memory %s", args[0])
				singleID = args[0]
			}
			return app.formatter(opts).WriteAction("delete", "memory", singleID, msg)
		},
	}
}

func mergeTags(existing, add, remove []string) []string {
	removeSet := make(map[string]struct{}, len(remove))
	for _, t := range remove {
		removeSet[t] = struct{}{}
	}
	seen := make(map[string]struct{}, len(existing)+len(add))
	out := make([]string, 0, len(existing)+len(add))
	for _, t := range existing {
		norm := strings.ToLower(strings.TrimSpace(t))
		if norm == "" {
			continue
		}
		if _, rm := removeSet[norm]; rm {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	for _, t := range add {
		if _, rm := removeSet[t]; rm {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}
