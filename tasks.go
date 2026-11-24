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

const taskDateLayout = "2006-01-02"

var errTaskListRequired = errors.New("set GTASKS_LIST_ID to a list ID from gtasks lists (or explicitly use @default)")

type taskService struct {
	api    *tasks.Service
	listID string
}

type createInput struct {
	Title string  `json:"title" jsonschema:"Title of the task"`
	Notes *string `json:"notes,omitempty" jsonschema:"Task notes"`
	Due   *string `json:"due,omitempty" jsonschema:"Scheduled date in YYYY-MM-DD format"`
}

type taskIDInput struct {
	ID string `json:"id" jsonschema:"Task ID returned by list or create"`
}

type updateInput struct {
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

type deleteOutput struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

func (s taskService) list(ctx context.Context) (taskListOutput, error) {
	if s.listID == "" {
		return taskListOutput{}, errTaskListRequired
	}
	result := taskListOutput{Tasks: []task{}}
	err := s.api.Tasks.List(s.listID).MaxResults(100).
		ShowCompleted(true).ShowHidden(true).Pages(ctx, func(page *tasks.Tasks) error {
		for _, item := range page.Items {
			result.Tasks = append(result.Tasks, fromGoogleTask(item))
		}
		return nil
	})
	return result, err
}

func (s taskService) get(ctx context.Context, id string) (task, error) {
	if s.listID == "" {
		return task{}, errTaskListRequired
	}
	if strings.TrimSpace(id) == "" {
		return task{}, errors.New("task ID is required")
	}
	return taskResult(s.api.Tasks.Get(s.listID, id).Context(ctx).Do())
}

func (s taskService) create(ctx context.Context, input createInput) (task, error) {
	if s.listID == "" {
		return task{}, errTaskListRequired
	}
	if input.Due != nil && *input.Due == "" {
		input.Due = nil
	}
	fields, err := taskFields(&input.Title, input.Notes, input.Due)
	if err != nil {
		return task{}, err
	}
	return taskResult(s.api.Tasks.Insert(s.listID, fields).Context(ctx).Do())
}

func (s taskService) update(ctx context.Context, input updateInput) (task, error) {
	if s.listID == "" {
		return task{}, errTaskListRequired
	}
	if strings.TrimSpace(input.ID) == "" {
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
	return taskResult(s.api.Tasks.Patch(s.listID, input.ID, fields).Context(ctx).Do())
}

func (s taskService) delete(ctx context.Context, id string) (deleteOutput, error) {
	if s.listID == "" {
		return deleteOutput{}, errTaskListRequired
	}
	if strings.TrimSpace(id) == "" {
		return deleteOutput{}, errors.New("task ID is required")
	}
	err := s.api.Tasks.Delete(s.listID, id).Context(ctx).Do()
	return deleteOutput{ID: id, Deleted: err == nil}, err
}

func taskFields(title, notes, due *string) (*tasks.Task, error) {
	task := &tasks.Task{}
	if title != nil {
		task.Title = strings.TrimSpace(*title)
		if task.Title == "" || utf8.RuneCountInString(task.Title) > 1024 {
			return nil, errors.New("title must contain 1 to 1024 characters")
		}
	}
	if notes != nil {
		if utf8.RuneCountInString(*notes) > 8192 {
			return nil, errors.New("notes must contain at most 8192 characters")
		}
		task.Notes = *notes
		task.ForceSendFields = []string{"Notes"}
	}
	if due != nil {
		if *due == "" {
			task.NullFields = []string{"Due"}
		} else {
			date, err := time.Parse(taskDateLayout, *due)
			if err != nil || date.Format(taskDateLayout) != *due || date.Year() == 0 {
				return nil, fmt.Errorf("invalid scheduled date %q, expected YYYY-MM-DD", *due)
			}
			task.Due = date.Format(time.RFC3339)
		}
	}
	return task, nil
}
