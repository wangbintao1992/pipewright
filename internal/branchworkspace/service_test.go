package branchworkspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huangchengsir/pipewright/internal/project"
	"github.com/huangchengsir/pipewright/internal/run"
	"github.com/huangchengsir/pipewright/internal/storetest"
)

type fakeProjects struct{ p *project.Project }

func (f fakeProjects) Get(_ context.Context, id string) (*project.Project, error) {
	if f.p != nil && f.p.ID == id {
		return f.p, nil
	}
	return nil, project.ErrNotFound
}

type fakeRuns struct {
	calls []run.Trigger
}

func (f *fakeRuns) Create(_ context.Context, projectID string, tr run.Trigger) (*run.Run, error) {
	f.calls = append(f.calls, tr)
	return &run.Run{ID: "run-1", ProjectID: projectID}, nil
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type repoFixture struct {
	remote string
}

func newRepoFixture(t *testing.T, withTest bool) repoFixture {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	gitRun(t, "", "init", "--bare", remote)
	work := filepath.Join(root, "work")
	gitRun(t, "", "clone", remote, work)
	gitRun(t, work, "checkout", "-b", "main")
	writeFile(t, work, "shared.txt", "line1\nline2\nline3\n")
	writeFile(t, work, "base.txt", "base\n")
	gitRun(t, work, "add", ".")
	gitRun(t, work, "commit", "-m", "init")
	gitRun(t, work, "push", "origin", "main")
	if withTest {
		gitRun(t, work, "checkout", "-b", "test")
		gitRun(t, work, "push", "origin", "test")
		gitRun(t, work, "checkout", "main")
	}
	// feature/a changes shared.txt line1 and adds a.txt
	gitRun(t, work, "checkout", "-b", "feature/a", "main")
	writeFile(t, work, "shared.txt", "line1-a\nline2\nline3\n")
	writeFile(t, work, "a.txt", "a\n")
	gitRun(t, work, "add", ".")
	gitRun(t, work, "commit", "-m", "feature a")
	gitRun(t, work, "push", "origin", "feature/a")
	// feature/b changes another file
	gitRun(t, work, "checkout", "-b", "feature/b", "main")
	writeFile(t, work, "b.txt", "b\n")
	gitRun(t, work, "add", ".")
	gitRun(t, work, "commit", "-m", "feature b")
	gitRun(t, work, "push", "origin", "feature/b")
	// conflict changes same line as feature/a
	gitRun(t, work, "checkout", "-b", "conflict", "main")
	writeFile(t, work, "shared.txt", "line1-conflict\nline2\nline3\n")
	gitRun(t, work, "add", ".")
	gitRun(t, work, "commit", "-m", "conflict")
	gitRun(t, work, "push", "origin", "conflict")
	// feature/c clean branch
	gitRun(t, work, "checkout", "-b", "feature/c", "main")
	writeFile(t, work, "c.txt", "c\n")
	gitRun(t, work, "add", ".")
	gitRun(t, work, "commit", "-m", "feature c")
	gitRun(t, work, "push", "origin", "feature/c")
	return repoFixture{remote: remote}
}

func newWorkspaceService(t *testing.T, remote string) (*Service, *fakeRuns) {
	t.Helper()
	db := storetest.Open(t)
	runs := &fakeRuns{}
	p := &project.Project{ID: "p1", Name: "p", RepoURL: remote, DefaultBranch: "main"}
	svc := New(db.DB, fakeProjects{p: p}, nil, runs, t.TempDir())
	svc.allowLocal = true
	return svc, runs
}

func remoteBranchSHA(t *testing.T, remote, branch string) (string, bool) {
	t.Helper()
	cmd := exec.Command("git", "ls-remote", remote, "refs/heads/"+branch)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(out))
	if len(fields) >= 1 {
		return fields[0], true
	}
	return "", false
}

func TestMergeAndRunSuccessAndWorkspacePersistence(t *testing.T) {
	fx := newRepoFixture(t, true)
	svc, runs := newWorkspaceService(t, fx.remote)
	ctx := context.Background()

	ws, err := svc.Get(ctx, "p1")
	if err != nil || len(ws.Branches) != 0 || ws.TargetBranch != "test" {
		t.Fatalf("initial workspace: %+v %v", ws, err)
	}
	res, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: []string{"feature/a", "feature/b"}, Actor: "admin"})
	if err != nil {
		t.Fatalf("MergeAndRun: %v", err)
	}
	if res.RunID != "run-1" || res.TargetBranch != "test" || !res.Changed || res.MergeCommit == "" {
		t.Fatalf("result: %+v", res)
	}
	if len(runs.calls) != 1 || runs.calls[0].Branch != "test" || runs.calls[0].Commit != res.MergeCommit {
		t.Fatalf("run trigger: %+v", runs.calls)
	}
	remoteTest, ok := remoteBranchSHA(t, fx.remote, "test")
	if !ok || remoteTest != res.MergeCommit {
		t.Fatalf("remote test=%q ok=%v want %q", remoteTest, ok, res.MergeCommit)
	}
	ws, err = svc.Get(ctx, "p1")
	if err != nil || strings.Join(ws.Branches, ",") != "feature/a,feature/b" {
		t.Fatalf("saved workspace: %+v %v", ws, err)
	}
	// Single branch also merges into test and triggers a run.
	res2, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: []string{"feature/c"}, Actor: "admin"})
	if err != nil || !res2.Changed || res2.RunID != "run-1" {
		t.Fatalf("single merge: %+v %v", res2, err)
	}
	ws, _ = svc.Get(ctx, "p1")
	if strings.Join(ws.Branches, ",") != "feature/c" {
		t.Fatalf("workspace after single: %+v", ws)
	}
	// Already-ancestor branch is a no-op push but still deploys test.
	res3, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: []string{"feature/c"}})
	if err != nil || res3.Changed || res3.MergeCommit != res2.MergeCommit {
		t.Fatalf("noop merge: %+v %v", res3, err)
	}
	if len(runs.calls) != 3 {
		t.Fatalf("runs=%d", len(runs.calls))
	}
}

func TestMergeConflictAbortsWithoutChangingRemote(t *testing.T) {
	fx := newRepoFixture(t, true)
	svc, runs := newWorkspaceService(t, fx.remote)
	ctx := context.Background()
	before, _ := remoteBranchSHA(t, fx.remote, "test")

	_, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: []string{"feature/a", "conflict"}})
	if !errors.Is(err, ErrMergeConflict) {
		t.Fatalf("expected merge conflict, got %v", err)
	}
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Branch != "conflict" {
		t.Fatalf("conflict detail: %#v", err)
	}
	found := false
	for _, p := range conflict.Paths {
		if p == "shared.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing conflicted path: %+v", conflict.Paths)
	}
	after, _ := remoteBranchSHA(t, fx.remote, "test")
	if after != before {
		t.Fatalf("remote test changed on conflict: %q -> %q", before, after)
	}
	if len(runs.calls) != 0 {
		t.Fatalf("run must not be created on conflict: %+v", runs.calls)
	}
	ws, _ := svc.Get(ctx, "p1")
	if len(ws.Branches) != 0 {
		t.Fatalf("workspace must stay unchanged: %+v", ws)
	}
	// Temp worktrees must be cleaned up.
	entries, _ := os.ReadDir(svc.cacheRoot)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "work-") {
			t.Fatalf("leftover worktree %s", e.Name())
		}
	}
}

func TestMergeCreatesMissingTestBranch(t *testing.T) {
	fx := newRepoFixture(t, false)
	if _, ok := remoteBranchSHA(t, fx.remote, "test"); ok {
		t.Fatal("fixture unexpectedly has test")
	}
	svc, runs := newWorkspaceService(t, fx.remote)
	res, err := svc.MergeAndRun(context.Background(), "p1", MergeInput{Branches: []string{"feature/a"}})
	if err != nil {
		t.Fatalf("merge creating test: %v", err)
	}
	if !res.Changed || res.RunID != "run-1" || len(runs.calls) != 1 {
		t.Fatalf("result=%+v runs=%d", res, len(runs.calls))
	}
	sha, ok := remoteBranchSHA(t, fx.remote, "test")
	if !ok || sha != res.MergeCommit {
		t.Fatalf("test branch missing/mismatch: %q ok=%v", sha, ok)
	}
}

func TestMergeValidation(t *testing.T) {
	fx := newRepoFixture(t, true)
	svc, _ := newWorkspaceService(t, fx.remote)
	ctx := context.Background()
	for _, branches := range [][]string{{}, {"test"}, {"feature/a", "feature/a"}, {"-bad"}, {"../x"}} {
		if _, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: branches}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("branches %v: want ErrInvalid, got %v", branches, err)
		}
	}
	if _, err := svc.MergeAndRun(ctx, "p1", MergeInput{Branches: []string{"missing-branch"}}); !errors.Is(err, ErrBranchNotFound) {
		t.Fatalf("missing branch: %v", err)
	}
}
