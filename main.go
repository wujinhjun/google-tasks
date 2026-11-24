package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"
)

type serviceLoader func(context.Context, string) (taskService, error)

func loadTaskService(ctx context.Context, listID string) (taskService, error) {
	creds, err := loadCredentials()
	if err != nil {
		return taskService{}, err
	}
	api, err := creds.service(ctx)
	return taskService{api: api, listID: listID}, err
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := newCommand(loadTaskService).ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "gtasks:", err)
		os.Exit(1)
	}
}

func newCommand(load serviceLoader) *cobra.Command {
	var compact bool
	root := &cobra.Command{
		Use:           "gtasks",
		Short:         "Manage a Google Tasks list through CLI and MCP",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().BoolVar(&compact, "json", false, "emit compact JSON (default is indented JSON)")

	run := func(needsList bool, action func(context.Context, taskService, *cobra.Command, []string) (any, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			listID := strings.TrimSpace(os.Getenv("GTASKS_LIST_ID"))
			if needsList && listID == "" {
				return errTaskListRequired
			}
			service, err := load(cmd.Context(), listID)
			if err != nil {
				return err
			}
			data, err := action(cmd.Context(), service, cmd, args)
			if err != nil {
				return err
			}
			if data == nil {
				return nil
			}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			if !compact {
				encoder.SetIndent("", "  ")
			}
			return encoder.Encode(data)
		}
	}

	login := &cobra.Command{
		Use: "login", Short: "Authorize access to Google Tasks", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			creds, err := loadCredentials()
			if err != nil {
				return err
			}
			if err := creds.login(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.ErrOrStderr(), "Google Tasks authorized.")
			return nil
		},
	}
	lists := &cobra.Command{
		Use: "lists", Short: "Manage task lists, or show all lists and their IDs", Args: cobra.NoArgs,
		RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, _ []string) (any, error) {
			return s.lists(ctx)
		}),
	}
	lists.AddCommand(
		&cobra.Command{
			Use: "get <id>", Short: "Read one task list", Args: cobra.ExactArgs(1),
			RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.getList(ctx, args[0])
			}),
		},
		&cobra.Command{
			Use: "add <title>", Short: "Create a task list", Args: cobra.ExactArgs(1),
			RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.createList(ctx, createListInput{Title: args[0]})
			}),
		},
		&cobra.Command{
			Use: "rename <id> <title>", Short: "Rename a task list", Args: cobra.ExactArgs(2),
			RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.renameList(ctx, renameListInput{ID: args[0], Title: args[1]})
			}),
		},
		&cobra.Command{
			Use: "delete <id>", Short: "Delete a task list and its tasks", Args: cobra.ExactArgs(1),
			Long: "Delete a task list and its tasks. Google also deletes any originals of assigned tasks in Docs or Chat.",
			RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.deleteList(ctx, args[0])
			}),
		},
	)
	list := &cobra.Command{
		Use: "list", Short: "List tasks, including completed tasks", Args: cobra.NoArgs,
		RunE: run(true, func(ctx context.Context, s taskService, _ *cobra.Command, _ []string) (any, error) {
			return s.list(ctx)
		}),
	}
	get := &cobra.Command{
		Use: "get <id>", Short: "Read one task", Args: cobra.ExactArgs(1),
		RunE: run(true, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
			return s.get(ctx, args[0])
		}),
	}
	add := &cobra.Command{
		Use: "add <title>", Short: "Create a task", Args: cobra.ExactArgs(1),
		RunE: run(true, func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			return s.create(ctx, createInput{Title: args[0], Notes: stringFlag(cmd, "notes"), Due: stringFlag(cmd, "due")})
		}),
	}
	add.Flags().String("notes", "", "task notes")
	add.Flags().String("due", "", "scheduled date (YYYY-MM-DD)")
	update := &cobra.Command{
		Use: "update <id>", Short: "Update task fields", Args: cobra.ExactArgs(1),
		RunE: run(true, func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			input := updateInput{
				ID: args[0], Title: stringFlag(cmd, "title"), Notes: stringFlag(cmd, "notes"), Due: stringFlag(cmd, "due"),
			}
			if cmd.Flags().Changed("completed") {
				completed, _ := cmd.Flags().GetBool("completed")
				input.Completed = &completed
			}
			return s.update(ctx, input)
		}),
	}
	update.Flags().String("title", "", "new title")
	update.Flags().String("notes", "", "new notes (empty clears notes)")
	update.Flags().String("due", "", "new scheduled date (YYYY-MM-DD, empty clears date)")
	update.Flags().Bool("completed", false, "complete the task, or use --completed=false to reopen it")
	complete := &cobra.Command{
		Use: "complete <id>", Short: "Mark a task complete", Args: cobra.ExactArgs(1),
		RunE: run(true, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
			completed := true
			return s.update(ctx, updateInput{ID: args[0], Completed: &completed})
		}),
	}
	remove := &cobra.Command{
		Use: "delete <id>", Short: "Delete a task", Args: cobra.ExactArgs(1),
		RunE: run(true, func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
			return s.delete(ctx, args[0])
		}),
	}
	mcp := &cobra.Command{
		Use: "mcp", Short: "Serve Google Tasks tools over MCP stdio", Args: cobra.NoArgs,
		RunE: run(false, func(ctx context.Context, s taskService, _ *cobra.Command, _ []string) (any, error) {
			return nil, serveMCP(ctx, s)
		}),
	}

	root.AddCommand(login, lists, list, get, add, update, complete, remove, mcp)
	return root
}

func stringFlag(cmd *cobra.Command, name string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	value, _ := cmd.Flags().GetString(name)
	return &value
}
