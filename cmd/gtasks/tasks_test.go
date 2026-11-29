package main

import (
	"context"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestResolveListID(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "@default"},
		{"   ", "@default"},
		{"@default", "@default"},
		{" list-123 ", "list-123"},
	}
	for _, tc := range cases {
		if got := resolveListID(tc.in); got != tc.want {
			t.Errorf("resolveListID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTaskFieldsValidation(t *testing.T) {
	longTitle := strings.Repeat("你", 1025)
	maxTitle := strings.Repeat("你", 1024)
	longNotes := strings.Repeat("a", 8193)

	t.Run("valid max unicode title", func(t *testing.T) {
		got, err := taskFields(strPtr("  "+maxTitle+"  "), strPtr("notes"), strPtr("2026-11-27"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Title != maxTitle {
			t.Fatalf("title not trimmed properly")
		}
		if got.Due != "2026-11-27T00:00:00Z" {
			t.Fatalf("due = %q, want 2026-11-27T00:00:00Z", got.Due)
		}
	})

	t.Run("clear notes and due", func(t *testing.T) {
		got, err := taskFields(nil, strPtr(""), strPtr(""))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ForceSendFields) != 1 || got.ForceSendFields[0] != "Notes" {
			t.Fatalf("ForceSendFields = %v, want [Notes]", got.ForceSendFields)
		}
		if len(got.NullFields) != 1 || got.NullFields[0] != "Due" {
			t.Fatalf("NullFields = %v, want [Due]", got.NullFields)
		}
	})

	invalid := []struct {
		name    string
		title   *string
		notes   *string
		due     *string
		wantErr string
	}{
		{name: "blank title", title: strPtr("   "), wantErr: "title must contain 1 to 1024"},
		{name: "title too long", title: strPtr(longTitle), wantErr: "title must contain 1 to 1024"},
		{name: "notes too long", notes: strPtr(longNotes), wantErr: "notes must contain at most 8192"},
		{name: "invalid date format", due: strPtr("2026/11/27"), wantErr: "invalid scheduled date"},
		{name: "nonexistent calendar date", due: strPtr("2026-02-30"), wantErr: "invalid scheduled date"},
		{name: "year zero rejected", due: strPtr("0000-01-01"), wantErr: "invalid scheduled date"},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			_, err := taskFields(tc.title, tc.notes, tc.due)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestTaskServiceValidation(t *testing.T) {
	svc := taskService{}
	ctx := context.Background()

	if _, err := svc.get(ctx, taskIDInput{ID: "   "}); err == nil || !strings.Contains(err.Error(), "task ID is required") {
		t.Fatalf("get blank ID err = %v", err)
	}
	if _, err := svc.update(ctx, updateInput{ID: "   ", Title: strPtr("x")}); err == nil || !strings.Contains(err.Error(), "task ID is required") {
		t.Fatalf("update blank ID err = %v", err)
	}
	if _, err := svc.update(ctx, updateInput{ID: "task1"}); err == nil || !strings.Contains(err.Error(), "specify at least one field") {
		t.Fatalf("update no fields err = %v", err)
	}
	if _, err := svc.delete(ctx, taskIDInput{ID: "  "}); err == nil || !strings.Contains(err.Error(), "task ID is required") {
		t.Fatalf("delete blank ID err = %v", err)
	}
}
