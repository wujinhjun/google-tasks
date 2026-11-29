package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/api/option"
	"google.golang.org/api/tasks/v1"
)

func TestCRUDThroughCLIAndMCP(t *testing.T) {
	const defaultRoute = "/tasks/v1/lists/@default/tasks"
	const projectsRoute = "/tasks/v1/lists/projects/tasks"
	const listsRoute = "/tasks/v1/users/@me/lists"

	type request struct {
		method        string
		path          string
		page          string
		showCompleted string
		showHidden    string
		body          map[string]any
	}
	requests := make(chan request, 64)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		q := r.URL.Query()
		page := q.Get("pageToken")
		requests <- request{
			method:        r.Method,
			path:          r.URL.Path,
			page:          page,
			showCompleted: q.Get("showCompleted"),
			showHidden:    q.Get("showHidden"),
			body:          body,
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && (r.URL.Path == defaultRoute || r.URL.Path == projectsRoute):
			if page == "" {
				_, _ = w.Write([]byte(`{"items":[{"id":"task1","title":"Open"}],"nextPageToken":"second"}`))
			} else {
				_, _ = w.Write([]byte(`{"items":[{"id":"task2","title":"Done"}]}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == listsRoute:
			if page == "" {
				_, _ = w.Write([]byte(`{"items":[{"id":"@default","title":"My Tasks"}],"nextPageToken":"second"}`))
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
	service := taskService{api: api}

	check := func(t *testing.T, want request) {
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

	runCLI := func(t *testing.T, args ...string) string {
		t.Helper()
		var output bytes.Buffer
		command := newCommand(func(_ context.Context) (taskService, error) {
			return service, nil
		})
		command.SetOut(&output)
		command.SetArgs(args)
		if err := command.ExecuteContext(ctx); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return output.String()
	}

	t.Run("CLI version and compact flag", func(t *testing.T) {
		out := runCLI(t, "--version")
		if !strings.Contains(out, "gtasks version ") {
			t.Fatalf("unexpected --version output: %q", out)
		}
		indented := runCLI(t, "lists")
		check(t, request{method: "GET", path: listsRoute})
		check(t, request{method: "GET", path: listsRoute, page: "second"})
		if !strings.Contains(indented, "\n  ") {
			t.Fatalf("expected indented JSON by default, got %q", indented)
		}
		compact := runCLI(t, "lists", "--compact")
		check(t, request{method: "GET", path: listsRoute})
		check(t, request{method: "GET", path: listsRoute, page: "second"})
		if strings.Contains(strings.TrimSpace(compact), "\n") {
			t.Fatalf("expected single-line compact JSON, got %q", compact)
		}
	})

	t.Run("CLI task CRUD default and custom list", func(t *testing.T) {
		runCLI(t, "add", "Example", "--due", "2026-11-27", "--compact")
		check(t, request{method: "POST", path: defaultRoute, body: map[string]any{"title": "Example", "due": "2026-11-27T00:00:00Z"}})

		var listed taskListOutput
		if err := json.Unmarshal([]byte(runCLI(t, "list", "--compact")), &listed); err != nil || len(listed.Tasks) != 2 {
			t.Fatalf("expected both pages, got %#v (%v)", listed, err)
		}
		check(t, request{method: "GET", path: defaultRoute, showCompleted: "false", showHidden: "false"})
		check(t, request{method: "GET", path: defaultRoute, page: "second", showCompleted: "false", showHidden: "false"})

		runCLI(t, "list", "--list", "projects", "--include-completed", "--compact")
		check(t, request{method: "GET", path: projectsRoute, showCompleted: "true", showHidden: "true"})
		check(t, request{method: "GET", path: projectsRoute, page: "second", showCompleted: "true", showHidden: "true"})

		runCLI(t, "get", " task1 ", "--list", "projects", "--compact")
		check(t, request{method: "GET", path: projectsRoute + "/task1"})

		runCLI(t, "update", "task1", "--notes=", "--due=", "--completed=false", "--compact")
		check(t, request{method: "PATCH", path: defaultRoute + "/task1", body: map[string]any{
			"notes": "", "due": nil, "status": "needsAction", "completed": nil,
		}})

		runCLI(t, "complete", "task1", "--list", "projects", "--compact")
		check(t, request{method: "PATCH", path: projectsRoute + "/task1", body: map[string]any{"status": "completed"}})

		runCLI(t, "delete", "task1", "--compact")
		check(t, request{method: "DELETE", path: defaultRoute + "/task1"})
	})

	t.Run("CLI task list CRUD", func(t *testing.T) {
		runCLI(t, "lists", "add", "Projects", "--compact")
		check(t, request{method: "POST", path: listsRoute, body: map[string]any{"title": "Projects"}})

		var lists taskListsOutput
		if err := json.Unmarshal([]byte(runCLI(t, "lists", "--compact")), &lists); err != nil || len(lists.Lists) != 2 || lists.Lists[1].ID != "projects" {
			t.Fatalf("expected wrapped lists output with both pages, got %#v (%v)", lists, err)
		}
		check(t, request{method: "GET", path: listsRoute})
		check(t, request{method: "GET", path: listsRoute, page: "second"})

		runCLI(t, "lists", "get", "projects", "--compact")
		check(t, request{method: "GET", path: listsRoute + "/projects"})

		runCLI(t, "lists", "rename", "projects", "Active Projects", "--compact")
		check(t, request{method: "PATCH", path: listsRoute + "/projects", body: map[string]any{"title": "Active Projects"}})

		runCLI(t, "lists", "delete", "projects", "--compact")
		check(t, request{method: "DELETE", path: listsRoute + "/projects"})
	})

	t.Run("MCP tools annotations and CRUD", func(t *testing.T) {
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

		toolsResp, err := client.ListTools(ctx, &mcp.ListToolsParams{})
		if err != nil {
			t.Fatalf("ListTools: %v", err)
		}
		byName := map[string]*mcp.Tool{}
		for _, tool := range toolsResp.Tools {
			byName[tool.Name] = tool
		}
		for _, name := range []string{"list_tasks", "get_task", "list_task_lists", "get_task_list"} {
			if byName[name] == nil || byName[name].Annotations == nil || !byName[name].Annotations.ReadOnlyHint {
				t.Fatalf("expected %s to have ReadOnlyHint=true", name)
			}
		}
		for _, name := range []string{"delete_task", "delete_task_list"} {
			ann := byName[name].Annotations
			if ann == nil || ann.DestructiveHint == nil || !*ann.DestructiveHint {
				t.Fatalf("expected %s to have DestructiveHint=true", name)
			}
		}

		call := func(name string, arguments map[string]any) {
			t.Helper()
			result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
			if err != nil || result.IsError || result.StructuredContent == nil {
				t.Fatalf("%s: %+v (%v)", name, result, err)
			}
		}

		call("add_task", map[string]any{"title": "Example"})
		check(t, request{method: "POST", path: defaultRoute, body: map[string]any{"title": "Example"}})

		call("add_task", map[string]any{"list_id": "projects", "title": "Scoped"})
		check(t, request{method: "POST", path: projectsRoute, body: map[string]any{"title": "Scoped"}})

		call("list_tasks", map[string]any{})
		check(t, request{method: "GET", path: defaultRoute, showCompleted: "false", showHidden: "false"})
		check(t, request{method: "GET", path: defaultRoute, page: "second", showCompleted: "false", showHidden: "false"})

		call("list_tasks", map[string]any{"list_id": "projects", "include_completed": true})
		check(t, request{method: "GET", path: projectsRoute, showCompleted: "true", showHidden: "true"})
		check(t, request{method: "GET", path: projectsRoute, page: "second", showCompleted: "true", showHidden: "true"})

		call("get_task", map[string]any{"id": "task1"})
		check(t, request{method: "GET", path: defaultRoute + "/task1"})

		call("update_task", map[string]any{"list_id": "projects", "id": "task1", "completed": false})
		check(t, request{method: "PATCH", path: projectsRoute + "/task1", body: map[string]any{"status": "needsAction", "completed": nil}})

		call("delete_task", map[string]any{"id": "task1"})
		check(t, request{method: "DELETE", path: defaultRoute + "/task1"})

		call("create_task_list", map[string]any{"title": "Projects"})
		check(t, request{method: "POST", path: listsRoute, body: map[string]any{"title": "Projects"}})

		call("list_task_lists", map[string]any{})
		check(t, request{method: "GET", path: listsRoute})
		check(t, request{method: "GET", path: listsRoute, page: "second"})

		call("get_task_list", map[string]any{"id": "projects"})
		check(t, request{method: "GET", path: listsRoute + "/projects"})

		call("rename_task_list", map[string]any{"id": "projects", "title": "Active Projects"})
		check(t, request{method: "PATCH", path: listsRoute + "/projects", body: map[string]any{"title": "Active Projects"}})

		call("delete_task_list", map[string]any{"id": "projects"})
		check(t, request{method: "DELETE", path: listsRoute + "/projects"})

		result, err := client.CallTool(ctx, &mcp.CallToolParams{
			Name: "delete_task_list", Arguments: map[string]any{"id": " @default "},
		})
		if err != nil || !result.IsError {
			t.Fatalf("expected tool error when deleting default list, got %+v (%v)", result, err)
		}
	})

	select {
	case unexpected := <-requests:
		t.Fatalf("unexpected API request: %#v", unexpected)
	default:
	}
}
