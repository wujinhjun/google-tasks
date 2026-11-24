package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serveMCP(ctx context.Context, service taskService) error {
	return newMCPServer(service).Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(service taskService) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "gtasks", Version: "0.2.0"}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_tasks", Description: "List tasks in the configured Google Tasks list, including completed tasks.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, taskListOutput, error) {
		result, err := service.list(ctx)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_task", Description: "Get one task by ID from the configured Google Tasks list.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input taskIDInput) (*mcp.CallToolResult, task, error) {
		result, err := service.get(ctx, input.ID)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "add_task", Description: "Create a task in the configured Google Tasks list.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input createInput) (*mcp.CallToolResult, task, error) {
		result, err := service.create(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "update_task", Description: "Update a task by ID in the configured list. Can also complete or reopen it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input updateInput) (*mcp.CallToolResult, task, error) {
		result, err := service.update(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "delete_task", Description: "Delete a task by ID from the configured list. For assigned tasks, Google also deletes the original task.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input taskIDInput) (*mcp.CallToolResult, deleteOutput, error) {
		result, err := service.delete(ctx, input.ID)
		return nil, result, err
	})
	type taskListsOutput struct {
		Lists []taskList `json:"lists"`
	}
	mcp.AddTool(server, &mcp.Tool{
		Name: "list_task_lists", Description: "List the Google Tasks lists in the account.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, taskListsOutput, error) {
		lists, err := service.lists(ctx)
		return nil, taskListsOutput{Lists: lists}, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_task_list", Description: "Get a Google Tasks list by ID.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listIDInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.getList(ctx, input.ID)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "create_task_list", Description: "Create a Google Tasks list in the account.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input createListInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.createList(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "rename_task_list", Description: "Rename a Google Tasks list by ID.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input renameListInput) (*mcp.CallToolResult, taskList, error) {
		result, err := service.renameList(ctx, input)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_task_list",
		Description: "Delete a Google Tasks list and its tasks by ID. Google also deletes any originals of assigned tasks in Docs or Chat. The default list cannot be deleted.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listIDInput) (*mcp.CallToolResult, deleteOutput, error) {
		result, err := service.deleteList(ctx, input.ID)
		return nil, result, err
	})
	return server
}
