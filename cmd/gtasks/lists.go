package main

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"google.golang.org/api/tasks/v1"
)

type listIDInput struct {
	ID string `json:"id" jsonschema:"Task list ID returned by list_task_lists"`
}

type createListInput struct {
	Title string `json:"title" jsonschema:"Name of the new task list"`
}

type renameListInput struct {
	ID    string `json:"id" jsonschema:"Task list ID returned by list_task_lists"`
	Title string `json:"title" jsonschema:"New name for the task list"`
}

type taskList struct {
	ID       string `json:"id,omitempty"`
	Title    string `json:"title,omitempty"`
	Updated  string `json:"updated,omitempty"`
	Kind     string `json:"kind,omitempty"`
	ETag     string `json:"etag,omitempty"`
	SelfLink string `json:"selfLink,omitempty"`
}

type taskListsOutput struct {
	Lists []taskList `json:"lists"`
}

func listResult(value *tasks.TaskList, err error) (taskList, error) {
	if err != nil {
		return taskList{}, err
	}
	return fromGoogleList(value), nil
}

func fromGoogleList(value *tasks.TaskList) taskList {
	return taskList{
		ID: value.Id, Title: value.Title, Updated: value.Updated,
		Kind: value.Kind, ETag: value.Etag, SelfLink: value.SelfLink,
	}
}

func (s taskService) lists(ctx context.Context) (taskListsOutput, error) {
	result := taskListsOutput{Lists: []taskList{}}
	err := s.api.Tasklists.List().MaxResults(100).Pages(ctx, func(page *tasks.TaskLists) error {
		for _, item := range page.Items {
			result.Lists = append(result.Lists, fromGoogleList(item))
		}
		return nil
	})
	return result, err
}

func (s taskService) getList(ctx context.Context, id string) (taskList, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return taskList{}, errors.New("task list ID is required")
	}
	return listResult(s.api.Tasklists.Get(id).Context(ctx).Do())
}

func (s taskService) createList(ctx context.Context, input createListInput) (taskList, error) {
	fields, err := listFields(input.Title)
	if err != nil {
		return taskList{}, err
	}
	return listResult(s.api.Tasklists.Insert(fields).Context(ctx).Do())
}

func (s taskService) renameList(ctx context.Context, input renameListInput) (taskList, error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return taskList{}, errors.New("task list ID is required")
	}
	fields, err := listFields(input.Title)
	if err != nil {
		return taskList{}, err
	}
	return listResult(s.api.Tasklists.Patch(id, fields).Context(ctx).Do())
}

func (s taskService) deleteList(ctx context.Context, id string) (deleteOutput, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return deleteOutput{}, errors.New("task list ID is required")
	}
	if id == defaultTaskListID {
		return deleteOutput{}, errors.New("Google does not allow deleting the default task list")
	}
	err := s.api.Tasklists.Delete(id).Context(ctx).Do()
	return deleteOutput{ID: id, Deleted: err == nil}, err
}

func listFields(title string) (*tasks.TaskList, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 1024 {
		return nil, errors.New("task list title must contain 1 to 1024 characters")
	}
	return &tasks.TaskList{Title: title}, nil
}
