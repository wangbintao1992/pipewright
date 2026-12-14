package run

import (
	"context"
	"testing"
)

func TestRecentBranchesOrdersDistinctBranchesAndLimits(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	projectID := seedProject(t, db)
	ctx := context.Background()
	insert := func(id, branch, createdAt string) {
		t.Helper()
		if _, err := db.Exec(
			`INSERT INTO pipeline_runs(id, project_id, status, trigger_type, trigger_branch, created_at) VALUES(?,?,?,?,?,?)`,
			id, projectID, StatusSuccess, TriggerManual, branch, createdAt,
		); err != nil {
			t.Fatal(err)
		}
	}
	insert("r1", "main", "2026-12-10T01:00:00Z")
	insert("r2", "feature/a", "2026-12-10T02:00:00Z")
	insert("r3", "main", "2026-12-10T03:00:00Z")
	insert("r4", "feature/b", "2026-12-10T04:00:00Z")
	insert("r5", "", "2026-12-10T05:00:00Z")
	insert("r6", "feature/c", "2026-12-10T06:00:00Z")

	got, err := svc.RecentBranches(ctx, projectID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("recent branches=%d want 3: %+v", len(got), got)
	}
	want := []RecentBranch{
		{Branch: "feature/c", LastUsedAt: "2026-12-10T06:00:00Z"},
		{Branch: "feature/b", LastUsedAt: "2026-12-10T04:00:00Z"},
		{Branch: "main", LastUsedAt: "2026-12-10T03:00:00Z"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("recent[%d]=%+v want %+v", i, got[i], want[i])
		}
	}

	// A larger limit is still capped at 3.
	clamped, err := svc.RecentBranches(ctx, projectID, 99)
	if err != nil || len(clamped) != 3 {
		t.Fatalf("clamped recent=%d err=%v", len(clamped), err)
	}
}

func TestRecentBranchesNoHistoryReturnsEmptySlice(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	projectID := seedProject(t, db)
	got, err := svc.RecentBranches(context.Background(), projectID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", got)
	}
}
