// Package branchworkspace implements the multi-branch workspace flow:
// selected repository branches are merged into the fixed "test" branch with
// real local git commands; conflicts abort the merge without touching the
// remote, and a successful merge triggers a normal deployment run on "test".
package branchworkspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/huangchengsir/pipewright/internal/configstate"
	"github.com/huangchengsir/pipewright/internal/project"
	"github.com/huangchengsir/pipewright/internal/run"
	"github.com/huangchengsir/pipewright/internal/store"
	"github.com/huangchengsir/pipewright/internal/tenancy"
	"github.com/huangchengsir/pipewright/internal/vault"
)

// TargetBranch is fixed for every multi-branch workspace.
const TargetBranch = "test"

const maxBranches = 20

var (
	ErrInvalid            = errors.New("branch workspace: invalid branches")
	ErrBranchNotFound     = errors.New("branch workspace: branch not found")
	ErrMergeConflict      = errors.New("branch workspace: merge conflict")
	ErrTargetDrift        = errors.New("branch workspace: remote test branch moved")
	ErrGitUnavailable     = errors.New("branch workspace: git binary unavailable")
	ErrGitAuth            = errors.New("branch workspace: git authentication unavailable")
	ErrGitAuthUnsupported = errors.New("branch workspace: unsupported git credential")
	ErrRepository         = errors.New("branch workspace: repository operation failed")
	ErrUnavailable        = errors.New("branch workspace: service unavailable")
)

// ConflictError carries the failed branch and conflicted paths for the UI.
type ConflictError struct {
	Branch string
	Paths  []string
}

func (e *ConflictError) Error() string {
	if len(e.Paths) == 0 {
		return fmt.Sprintf("merge conflict on branch %s", e.Branch)
	}
	return fmt.Sprintf("merge conflict on branch %s: %s", e.Branch, strings.Join(e.Paths, ", "))
}
func (e *ConflictError) Unwrap() error { return ErrMergeConflict }

// RunCreateError reports a successful merge/push whose deployment run could not
// be created. The test branch is already updated at this point.
type RunCreateError struct {
	Result MergeResult
	Err    error
}

func (e *RunCreateError) Error() string {
	return "branch workspace: merged but creating run failed: " + e.Err.Error()
}
func (e *RunCreateError) Unwrap() error { return e.Err }

// ProjectGetter is the narrow project dependency used by this service.
type ProjectGetter interface {
	Get(context.Context, string) (*project.Project, error)
}

// RunCreator is the narrow run dependency used to start deployment on "test".
type RunCreator interface {
	Create(context.Context, string, run.Trigger) (*run.Run, error)
}

// Service implements the independent multi-branch workspace module.
type Service struct {
	db         *sql.DB
	projects   ProjectGetter
	vault      vault.Vault
	runs       RunCreator
	cacheRoot  string
	gitPath    string
	allowLocal bool
	locks      sync.Map
}

// New constructs the workspace service. cacheRoot stores persistent bare fetch
// caches and per-operation temporary worktrees.
func New(db *sql.DB, projects ProjectGetter, credentials vault.Vault, runs RunCreator, cacheRoot string) *Service {
	if strings.TrimSpace(cacheRoot) == "" {
		cacheRoot = filepath.Join(os.TempDir(), "pipewright-branch-workspaces")
	}
	return &Service{db: db, projects: projects, vault: credentials, runs: runs, cacheRoot: cacheRoot, gitPath: "git"}
}

// Workspace is the persisted per-project workspace state.
type Workspace struct {
	ProjectID    string   `json:"projectId"`
	TargetBranch string   `json:"targetBranch"`
	Branches     []string `json:"branches"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
}

// MergeInput is the merge-and-deploy request.
type MergeInput struct {
	Branches []string
	Params   map[string]string
	Actor    string
}

// MergeResult is returned after a successful merge and run creation.
type MergeResult struct {
	RunID          string    `json:"runId"`
	TargetBranch   string    `json:"targetBranch"`
	MergeCommit    string    `json:"mergeCommit"`
	MergedBranches []string  `json:"mergedBranches"`
	Changed        bool      `json:"changed"`
	Workspace      Workspace `json:"workspace"`
}

// Get returns the current workspace branches for a project.
func (s *Service) Get(ctx context.Context, projectID string) (*Workspace, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" || s.db == nil || s.projects == nil {
		return nil, ErrInvalid
	}
	if err := tenancy.CheckRunAdmission(ctx, s.db, projectID, "new-resource"); err != nil {
		return nil, err
	}
	if _, err := s.projects.Get(ctx, projectID); err != nil {
		return nil, err
	}
	ws := &Workspace{ProjectID: projectID, TargetBranch: TargetBranch, Branches: []string{}}
	var raw, updated string
	err := configstate.Queryer(ctx, s.db).QueryRowContext(ctx,
		`SELECT branches_json, updated_at FROM project_branch_workspaces WHERE project_id = ?`, projectID,
	).Scan(&raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ws, nil
	}
	if err != nil {
		return nil, fmt.Errorf("branch workspace: load workspace: %w", err)
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &ws.Branches); err != nil {
			return nil, fmt.Errorf("branch workspace: parse workspace: %w", err)
		}
	}
	if ws.Branches == nil {
		ws.Branches = []string{}
	}
	ws.UpdatedAt = updated
	return ws, nil
}

// MergeAndRun merges the selected branches into "test" via local git commands
// and, on success, pushes "test" and starts a normal run on that branch.
func (s *Service) MergeAndRun(ctx context.Context, projectID string, in MergeInput) (*MergeResult, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" || s.db == nil || s.projects == nil || s.runs == nil {
		return nil, ErrInvalid
	}
	branches, err := normalizeBranches(in.Branches)
	if err != nil {
		return nil, err
	}
	if err := tenancy.CheckRunAdmission(ctx, s.db, projectID, "new-resource"); err != nil {
		return nil, err
	}

	mu := s.projectLock(projectID)
	mu.Lock()
	defer mu.Unlock()

	opCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	p, err := s.projects.Get(opCtx, projectID)
	if err != nil {
		return nil, err
	}
	repoURL, gitEnv, releaseAuth, err := s.prepareGitAuth(opCtx, p)
	if err != nil {
		return nil, err
	}
	defer releaseAuth()

	mergeCommit, _, changed, err := s.mergeIntoTest(opCtx, projectID, repoURL, gitEnv, branches)
	if err != nil {
		return nil, err
	}
	ws, err := s.saveWorkspace(opCtx, projectID, branches)
	if err != nil {
		return nil, err
	}
	rn, err := s.runs.Create(opCtx, projectID, run.Trigger{
		Type:   run.TriggerManual,
		Branch: TargetBranch,
		Commit: mergeCommit,
		Actor:  in.Actor,
		Params: in.Params,
	})
	if err != nil {
		result := MergeResult{
			TargetBranch:   TargetBranch,
			MergeCommit:    mergeCommit,
			MergedBranches: branches,
			Changed:        changed,
			Workspace:      *ws,
		}
		return &result, &RunCreateError{Result: result, Err: err}
	}
	return &MergeResult{
		RunID:          rn.ID,
		TargetBranch:   TargetBranch,
		MergeCommit:    mergeCommit,
		MergedBranches: branches,
		Changed:        changed,
		Workspace:      *ws,
	}, nil
}

func (s *Service) projectLock(projectID string) *sync.Mutex {
	v, _ := s.locks.LoadOrStore(projectID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func normalizeBranches(in []string) ([]string, error) {
	if len(in) == 0 || len(in) > maxBranches {
		return nil, ErrInvalid
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		b := strings.TrimSpace(raw)
		if b == "" || len(b) > 160 || strings.HasPrefix(b, "-") || b == TargetBranch || b == "HEAD" {
			return nil, ErrInvalid
		}
		if plumbing.NewBranchReferenceName(b).Validate() != nil {
			return nil, ErrInvalid
		}
		if seen[b] {
			return nil, ErrInvalid
		}
		seen[b] = true
		out = append(out, b)
	}
	return out, nil
}

func (s *Service) saveWorkspace(ctx context.Context, projectID string, branches []string) (*Workspace, error) {
	raw, err := json.Marshal(branches)
	if err != nil {
		return nil, ErrInvalid
	}
	now := time.Now().UTC().Format(time.RFC3339)
	stored := string(raw)
	err = configstate.WithWriteTxContext(ctx, s.db, func(txctx context.Context, q configstate.DBTX) error {
		if err := configstate.CheckMaintenanceAdmission(txctx, q); err != nil {
			return err
		}
		_, err := q.ExecContext(txctx, store.InsertSQL(store.DialectOf(s.db),
			"project_branch_workspaces",
			[]string{"project_id", "branches_json", "updated_at"},
			[]string{"?", "?", "?"},
			[]string{"project_id"},
			[]string{"branches_json", "updated_at"},
		), projectID, stored, now)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("branch workspace: save workspace: %w", err)
	}
	return &Workspace{ProjectID: projectID, TargetBranch: TargetBranch, Branches: append([]string(nil), branches...), UpdatedAt: now}, nil
}
