package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/spf13/cobra"
)

var version = "dev"

func resolveVersion() string {
	if version != "" && version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

type serviceLoader func(context.Context) (taskService, error)

func loadTaskService(ctx context.Context) (taskService, error) {
	creds, err := loadCredentials()
	if err != nil {
		return taskService{}, err
	}
	api, err := creds.service(ctx)
	return taskService{api: api}, err
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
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
		Short:         "Manage Google Tasks lists and tasks through CLI and MCP",
		Version:       resolveVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&compact, "compact", false, "emit compact single-line JSON (default is indented JSON)")

	run := func(action func(context.Context, taskService, *cobra.Command, []string) (any, error)) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			service, err := load(cmd.Context())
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
		Use:   "login",
		Short: "Authorize access to Google Tasks",
		Args:  cobra.NoArgs,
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
		Use:   "lists",
		Short: "Manage task lists, or show all lists and their IDs",
		Args:  cobra.NoArgs,
		RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, _ []string) (any, error) {
			return s.lists(ctx)
		}),
	}
	lists.AddCommand(
		&cobra.Command{
			Use:   "get <id>",
			Short: "Read one task list",
			Args:  cobra.ExactArgs(1),
			RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.getList(ctx, args[0])
			}),
		},
		&cobra.Command{
			Use:   "add <title>",
			Short: "Create a task list",
			Args:  cobra.ExactArgs(1),
			RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.createList(ctx, createListInput{Title: args[0]})
			}),
		},
		&cobra.Command{
			Use:   "rename <id> <title>",
			Short: "Rename a task list",
			Args:  cobra.ExactArgs(2),
			RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.renameList(ctx, renameListInput{ID: args[0], Title: args[1]})
			}),
		},
		&cobra.Command{
			Use:   "delete <id>",
			Short: "Delete a task list and its tasks",
			Long:  "Delete a task list and its tasks. Google also deletes any originals of assigned tasks in Docs or Chat.",
			Args:  cobra.ExactArgs(1),
			RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, args []string) (any, error) {
				return s.deleteList(ctx, args[0])
			}),
		},
	)

	list := &cobra.Command{
		Use:   "list",
		Short: "List tasks in a task list",
		Args:  cobra.NoArgs,
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, _ []string) (any, error) {
			includeCompleted, _ := cmd.Flags().GetBool("include-completed")
			return s.list(ctx, listTasksInput{
				ListID:           listFlag(cmd),
				IncludeCompleted: includeCompleted,
			})
		}),
	}
	addListFlag(list)
	list.Flags().Bool("include-completed", false, "include completed and hidden tasks")

	get := &cobra.Command{
		Use:   "get <id>",
		Short: "Read one task",
		Args:  cobra.ExactArgs(1),
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			return s.get(ctx, taskIDInput{ListID: listFlag(cmd), ID: args[0]})
		}),
	}
	addListFlag(get)

	add := &cobra.Command{
		Use:   "add <title>",
		Short: "Create a task",
		Args:  cobra.ExactArgs(1),
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			return s.create(ctx, createInput{
				ListID: listFlag(cmd),
				Title:  args[0],
				Notes:  stringFlag(cmd, "notes"),
				Due:    stringFlag(cmd, "due"),
			})
		}),
	}
	addListFlag(add)
	add.Flags().String("notes", "", "task notes")
	add.Flags().String("due", "", "scheduled date (YYYY-MM-DD)")

	update := &cobra.Command{
		Use:   "update <id>",
		Short: "Update task fields",
		Args:  cobra.ExactArgs(1),
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			input := updateInput{
				ListID: listFlag(cmd),
				ID:     args[0],
				Title:  stringFlag(cmd, "title"),
				Notes:  stringFlag(cmd, "notes"),
				Due:    stringFlag(cmd, "due"),
			}
			if cmd.Flags().Changed("completed") {
				completed, _ := cmd.Flags().GetBool("completed")
				input.Completed = &completed
			}
			return s.update(ctx, input)
		}),
	}
	addListFlag(update)
	update.Flags().String("title", "", "new title")
	update.Flags().String("notes", "", "new notes (empty clears notes)")
	update.Flags().String("due", "", "new scheduled date (YYYY-MM-DD, empty clears date)")
	update.Flags().Bool("completed", false, "complete the task, or use --completed=false to reopen it")

	complete := &cobra.Command{
		Use:   "complete <id>",
		Short: "Mark a task complete",
		Args:  cobra.ExactArgs(1),
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			completed := true
			return s.update(ctx, updateInput{ListID: listFlag(cmd), ID: args[0], Completed: &completed})
		}),
	}
	addListFlag(complete)

	remove := &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a task",
		Args:  cobra.ExactArgs(1),
		RunE: run(func(ctx context.Context, s taskService, cmd *cobra.Command, args []string) (any, error) {
			return s.delete(ctx, taskIDInput{ListID: listFlag(cmd), ID: args[0]})
		}),
	}
	addListFlag(remove)

	mcpCmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve Google Tasks tools over MCP stdio",
		Args:  cobra.NoArgs,
		RunE: run(func(ctx context.Context, s taskService, _ *cobra.Command, _ []string) (any, error) {
			return nil, serveMCP(ctx, s)
		}),
	}

	root.AddCommand(login, lists, list, get, add, update, complete, remove, mcpCmd)
	return root
}

func addListFlag(cmd *cobra.Command) {
	cmd.Flags().String("list", defaultTaskListID, "task list ID")
}

func listFlag(cmd *cobra.Command) string {
	value, _ := cmd.Flags().GetString("list")
	return value
}

func stringFlag(cmd *cobra.Command, name string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	value, _ := cmd.Flags().GetString(name)
	return &value
}
