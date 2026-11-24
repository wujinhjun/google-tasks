package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/api/option"
	"google.golang.org/api/tasks/v1"
)

func TestCRUDThroughCLIAndMCP(t *testing.T) {
	const route = "/tasks/v1/lists/inbox/tasks"
	const listsRoute = "/tasks/v1/users/@me/lists"
	type request struct {
		method, path, page string
		body               map[string]any
	}
	requests := make(chan request, 32)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		page := r.URL.Query().Get("pageToken")
		requests <- request{r.Method, r.URL.Path, page, body}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == route:
			if r.URL.Query().Get("showHidden") != "true" || r.URL.Query().Get("showCompleted") != "true" {
				http.Error(w, "completed tasks were excluded", http.StatusBadRequest)
				return
			}
			if page == "" {
				_, _ = w.Write([]byte(`{"items":[{"id":"task1"}],"nextPageToken":"second"}`))
			} else {
				_, _ = w.Write([]byte(`{"items":[{"id":"task2"}]}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == listsRoute:
			if page == "" {
				_, _ = w.Write([]byte(`{"items":[{"id":"inbox","title":"Inbox"}],"nextPageToken":"second"}`))
			} else {
				_, _ = w.Write([]byte(`{"items":[{"id":"projects","title":"Projects"}]}`))
			}
		case r.URL.Path == listsRoute || r.URL.Path == listsRoute+"/projects":
			_, _ = w.Write([]byte(`{"id":"projects","title":"Projects"}`))
		default:
			_, _ = w.Write([]byte(`{"id":"task1","title":"Example"}`))
		}
	}))
	defer fake.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	api, err := tasks.NewService(ctx, option.WithHTTPClient(fake.Client()), option.WithEndpoint(fake.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	service := taskService{api: api, listID: "inbox"}
	t.Setenv("GTASKS_LIST_ID", "inbox")

	check := func(want request) {
		t.Helper()
		select {
		case got := <-requests:
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("request = %#v, want %#v", got, want)
			}
		default:
			t.Fatal("no API request was received")
		}
	}

	runCLI := func(args ...string) string {
		t.Helper()
		var output bytes.Buffer
		command := newCommand(func(_ context.Context, listID string) (taskService, error) {
			return taskService{api: api, listID: listID}, nil
		})
		command.SetOut(&output)
		command.SetArgs(append(args, "--json"))
		if err := command.ExecuteContext(ctx); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !json.Valid(output.Bytes()) {
			t.Fatalf("invalid JSON for %v: %s", args, output.String())
		}
		return output.String()
	}

	runCLI("add", "Example", "--due", "2026-11-27")
	check(request{"POST", route, "", map[string]any{"title": "Example", "due": "2026-11-27T00:00:00Z"}})
	var listed taskListOutput
	if err := json.Unmarshal([]byte(runCLI("list")), &listed); err != nil || len(listed.Tasks) != 2 {
		t.Fatalf("expected both pages, got %#v (%v)", listed, err)
	}
	check(request{"GET", route, "", nil})
	check(request{"GET", route, "second", nil})
	runCLI("get", "task1")
	check(request{"GET", route + "/task1", "", nil})
	runCLI("update", "task1", "--notes=", "--due=", "--completed=false")
	check(request{"PATCH", route + "/task1", "", map[string]any{
		"notes": "", "due": nil, "status": "needsAction", "completed": nil,
	}})
	runCLI("complete", "task1")
	check(request{"PATCH", route + "/task1", "", map[string]any{"status": "completed"}})
	runCLI("delete", "task1")
	check(request{"DELETE", route + "/task1", "", nil})

	connectMCP := func(service taskService) *mcp.ClientSession {
		t.Helper()
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		server, err := newMCPServer(service).Connect(ctx, serverTransport, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = server.Close() })
		client, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientTransport, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	client := connectMCP(service)

	call := func(name string, arguments map[string]any) {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		if err != nil || result.IsError || result.StructuredContent == nil {
			t.Fatalf("%s: %+v (%v)", name, result, err)
		}
	}
	call("add_task", map[string]any{"title": "Example"})
	check(request{"POST", route, "", map[string]any{"title": "Example"}})
	call("list_tasks", map[string]any{})
	check(request{"GET", route, "", nil})
	check(request{"GET", route, "second", nil})
	call("get_task", map[string]any{"id": "task1"})
	check(request{"GET", route + "/task1", "", nil})
	call("update_task", map[string]any{"id": "task1", "completed": false})
	check(request{"PATCH", route + "/task1", "", map[string]any{"status": "needsAction", "completed": nil}})
	call("delete_task", map[string]any{"id": "task1"})
	check(request{"DELETE", route + "/task1", "", nil})

	t.Setenv("GTASKS_LIST_ID", "")
	runCLI("lists", "add", "Projects")
	check(request{"POST", listsRoute, "", map[string]any{"title": "Projects"}})
	var lists []taskList
	if err := json.Unmarshal([]byte(runCLI("lists")), &lists); err != nil || len(lists) != 2 || lists[1].ID != "projects" {
		t.Fatalf("expected both list pages, got %#v (%v)", lists, err)
	}
	check(request{"GET", listsRoute, "", nil})
	check(request{"GET", listsRoute, "second", nil})
	runCLI("lists", "get", "projects")
	check(request{"GET", listsRoute + "/projects", "", nil})
	runCLI("lists", "rename", "projects", "Active Projects")
	check(request{"PATCH", listsRoute + "/projects", "", map[string]any{"title": "Active Projects"}})
	runCLI("lists", "delete", "projects")
	check(request{"DELETE", listsRoute + "/projects", "", nil})

	client = connectMCP(taskService{api: api})
	call("create_task_list", map[string]any{"title": "Projects"})
	check(request{"POST", listsRoute, "", map[string]any{"title": "Projects"}})
	call("list_task_lists", map[string]any{})
	check(request{"GET", listsRoute, "", nil})
	check(request{"GET", listsRoute, "second", nil})
	call("get_task_list", map[string]any{"id": "projects"})
	check(request{"GET", listsRoute + "/projects", "", nil})
	call("rename_task_list", map[string]any{"id": "projects", "title": "Active Projects"})
	check(request{"PATCH", listsRoute + "/projects", "", map[string]any{"title": "Active Projects"}})
	call("delete_task_list", map[string]any{"id": "projects"})
	check(request{"DELETE", listsRoute + "/projects", "", nil})

	result, err := client.CallTool(ctx, &mcp.CallToolParams{
		Name: "add_task", Arguments: map[string]any{"title": "Example"},
	})
	if err != nil || !result.IsError {
		t.Fatalf("expected a tool error when no task list is configured, got %+v (%v)", result, err)
	}
	result, err = client.CallTool(ctx, &mcp.CallToolParams{
		Name: "delete_task_list", Arguments: map[string]any{"id": "@default"},
	})
	if err != nil || !result.IsError {
		t.Fatalf("expected a tool error when deleting the default list, got %+v (%v)", result, err)
	}
	select {
	case unexpected := <-requests:
		t.Fatalf("unexpected API request: %#v", unexpected)
	default:
	}
}
