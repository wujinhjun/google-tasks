package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func boolPtr(v bool) *bool { return &v }

func serveMCP(ctx context.Context, service taskService) error {
	return newMCPServer(service).Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(service taskService) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "gtasks", Version: resolveVersion()}, nil)

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(true)}
	additive := &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}
	update := &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(true)}
	destructive := &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(true)}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_tasks",
		Description: "List tasks in a Google Tasks list (defaults to @default). Excludes completed tasks unless include_completed is true.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listTasksInput) (*mcp.CallToolResult, taskListOutput, error) {
		result, err := service.list(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_task",
		Description: "Get one task by ID from a Google Tasks list (defaults to @default).",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input taskIDInput) (*mcp.CallToolResult, task, error) {
		result, err := service.get(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "add_task",
		Description: "Create a task in a Google Tasks list (defaults to @default).",
		Annotations: additive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input createInput) (*mcp.CallToolResult, task, error) {
		result, err := service.create(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_task",
		Description: "Update a task by ID in a Google Tasks list (defaults to @default). Can also complete or reopen it.",
		Annotations: update,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input updateInput) (*mcp.CallToolResult, task, error) {
		result, err := service.update(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_task",
		Description: "Delete a task by ID from a Google Tasks list (defaults to @default). For assigned tasks, Google also deletes the original task.",
		Annotations: destructive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input taskIDInput) (*mcp.CallToolResult, deleteOutput, error) {
		result, err := service.delete(ctx, input)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_task_lists",
		Description: "List all Google Tasks lists in the account.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, taskListsOutput, error) {
		result, err := service.lists(ctx)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_task_list",
		Description: "Get a Google Tasks list by ID.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listIDInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.getList(ctx, input.ID)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_task_list",
		Description: "Create a Google Tasks list in the account.",
		Annotations: additive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input createListInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.createList(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "rename_task_list",
		Description: "Rename a Google Tasks list by ID.",
		Annotations: update,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input renameListInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.renameList(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_task_list",
		Description: "Delete a Google Tasks list and its tasks by ID. Google also deletes any originals of assigned tasks in Docs or Chat. The default list cannot be deleted.",
		Annotations: destructive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listIDInput) (*mcp.CallToolResult, deleteOutput, error) {
		result, err := service.deleteList(ctx, input.ID)
		return nil, result, err
	})

	return server
}
