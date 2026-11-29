package main

import (
	"context"
	"strings"
	"testing"
)

func TestListFieldsValidation(t *testing.T) {
	if got, err := listFields("  Projects  "); err != nil || got.Title != "Projects" {
		t.Fatalf("listFields valid = (%+v, %v)", got, err)
	}
	if _, err := listFields("   "); err == nil {
		t.Fatal("expected error for blank list title")
	}
	if _, err := listFields(strings.Repeat("x", 1025)); err == nil {
		t.Fatal("expected error for oversized list title")
	}
}

func TestListServiceValidation(t *testing.T) {
	svc := taskService{}
	ctx := context.Background()

	if _, err := svc.getList(ctx, "   "); err == nil || !strings.Contains(err.Error(), "task list ID is required") {
		t.Fatalf("getList blank err = %v", err)
	}
	if _, err := svc.renameList(ctx, renameListInput{ID: "  ", Title: "New"}); err == nil || !strings.Contains(err.Error(), "task list ID is required") {
		t.Fatalf("renameList blank err = %v", err)
	}
	if _, err := svc.deleteList(ctx, "   "); err == nil || !strings.Contains(err.Error(), "task list ID is required") {
		t.Fatalf("deleteList blank err = %v", err)
	}
	for _, id := range []string{"@default", "  @default  "} {
		if _, err := svc.deleteList(ctx, id); err == nil || !strings.Contains(err.Error(), "default task list") {
			t.Fatalf("deleteList(%q) err = %v, want default list error", id, err)
		}
	}
}
