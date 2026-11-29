package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/api/tasks/v1"
)

const (
	taskDateLayout    = "2006-01-02"
	defaultTaskListID = "@default"
)

type taskService struct {
	api *tasks.Service
}

type listTasksInput struct {
	ListID           string `json:"list_id,omitempty" jsonschema:"Task list ID. Defaults to @default."`
	IncludeCompleted bool   `json:"include_completed,omitempty" jsonschema:"Include completed and hidden tasks (defaults to false)."`
}

type createInput struct {
	ListID string  `json:"list_id,omitempty" jsonschema:"Task list ID. Defaults to @default."`
	Title  string  `json:"title" jsonschema:"Title of the task"`
	Notes  *string `json:"notes,omitempty" jsonschema:"Task notes"`
	Due    *string `json:"due,omitempty" jsonschema:"Scheduled date in YYYY-MM-DD format"`
}

type taskIDInput struct {
	ListID string `json:"list_id,omitempty" jsonschema:"Task list ID. Defaults to @default."`
	ID     string `json:"id" jsonschema:"Task ID returned by list_tasks or add_task"`
}

type updateInput struct {
	ListID    string  `json:"list_id,omitempty" jsonschema:"Task list ID. Defaults to @default."`
	ID        string  `json:"id" jsonschema:"Task ID"`
	Title     *string `json:"title,omitempty" jsonschema:"New title"`
	Notes     *string `json:"notes,omitempty" jsonschema:"New notes. An empty string clears the notes."`
	Due       *string `json:"due,omitempty" jsonschema:"New scheduled date (YYYY-MM-DD). An empty string clears the date."`
	Completed *bool   `json:"completed,omitempty" jsonschema:"True to complete the task or false to reopen it"`
}

type task struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	Notes       string  `json:"notes,omitempty"`
	Due         string  `json:"due,omitempty"`
	Completed   *string `json:"completed,omitempty"`
	Updated     string  `json:"updated,omitempty"`
	Parent      string  `json:"parent,omitempty"`
	Position    string  `json:"position,omitempty"`
	WebViewLink string  `json:"webViewLink,omitempty"`
}

type taskListOutput struct {
	Tasks []task `json:"tasks"`
}

type deleteOutput struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

func resolveListID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return defaultTaskListID
	}
	return id
}

func taskResult(value *tasks.Task, err error) (task, error) {
	if err != nil {
		return task{}, err
	}
	return fromGoogleTask(value), nil
}

func fromGoogleTask(value *tasks.Task) task {
	return task{
		ID: value.Id, Title: value.Title, Status: value.Status, Notes: value.Notes,
		Due: value.Due, Completed: value.Completed, Updated: value.Updated,
		Parent: value.Parent, Position: value.Position, WebViewLink: value.WebViewLink,
	}
}

func (s taskService) list(ctx context.Context, input listTasksInput) (taskListOutput, error) {
	listID := resolveListID(input.ListID)
	result := taskListOutput{Tasks: []task{}}
	err := s.api.Tasks.List(listID).MaxResults(100).
		ShowCompleted(input.IncludeCompleted).ShowHidden(input.IncludeCompleted).
		Pages(ctx, func(page *tasks.Tasks) error {
			for _, item := range page.Items {
				result.Tasks = append(result.Tasks, fromGoogleTask(item))
			}
			return nil
		})
	return result, err
}

func (s taskService) get(ctx context.Context, input taskIDInput) (task, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return task{}, errors.New("task ID is required")
	}
	return taskResult(s.api.Tasks.Get(resolveListID(input.ListID), id).Context(ctx).Do())
}

func (s taskService) create(ctx context.Context, input createInput) (task, error) {
	if input.Due != nil && *input.Due == "" {
		input.Due = nil
	}
	fields, err := taskFields(&input.Title, input.Notes, input.Due)
	if err != nil {
		return task{}, err
	}
	return taskResult(s.api.Tasks.Insert(resolveListID(input.ListID), fields).Context(ctx).Do())
}

func (s taskService) update(ctx context.Context, input updateInput) (task, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return task{}, errors.New("task ID is required")
	}
	if input.Title == nil && input.Notes == nil && input.Due == nil && input.Completed == nil {
		return task{}, errors.New("specify at least one field to update")
	}
	fields, err := taskFields(input.Title, input.Notes, input.Due)
	if err != nil {
		return task{}, err
	}
	if input.Completed != nil {
		fields.Status = "needsAction"
		if *input.Completed {
			fields.Status = "completed"
		} else {
			fields.NullFields = append(fields.NullFields, "Completed")
		}
	}
	return taskResult(s.api.Tasks.Patch(resolveListID(input.ListID), id, fields).Context(ctx).Do())
}

func (s taskService) delete(ctx context.Context, input taskIDInput) (deleteOutput, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return deleteOutput{}, errors.New("task ID is required")
	}
	err := s.api.Tasks.Delete(resolveListID(input.ListID), id).Context(ctx).Do()
	return deleteOutput{ID: id, Deleted: err == nil}, err
}

func taskFields(title, notes, due *string) (*tasks.Task, error) {
	item := &tasks.Task{}
	if title != nil {
		item.Title = strings.TrimSpace(*title)
		if item.Title == "" || utf8.RuneCountInString(item.Title) > 1024 {
			return nil, errors.New("title must contain 1 to 1024 characters")
		}
	}
	if notes != nil {
		if utf8.RuneCountInString(*notes) > 8192 {
			return nil, errors.New("notes must contain at most 8192 characters")
		}
		item.Notes = *notes
		item.ForceSendFields = []string{"Notes"}
	}
	if due != nil {
		if *due == "" {
			item.NullFields = []string{"Due"}
		} else {
			date, err := time.Parse(taskDateLayout, *due)
			if err != nil || date.Format(taskDateLayout) != *due || date.Year() == 0 {
				return nil, fmt.Errorf("invalid scheduled date %q, expected YYYY-MM-DD", *due)
			}
			item.Due = date.Format(time.RFC3339)
		}
	}
	return item, nil
}
