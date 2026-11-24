package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func serveMCP(ctx context.Context, service taskService) error {
	return newMCPServer(service).Run(ctx, &mcp.StdioTransport{})
}

func newMCPServer(service taskService) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "gtasks", Version: "0.1.0"}, nil)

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
	return server
}
