package branchworkspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huangchengsir/pipewright/internal/gitauth"
	"github.com/huangchengsir/pipewright/internal/project"
	"github.com/huangchengsir/pipewright/internal/vault"
)

type gitCommandError struct {
	code   int
	stderr string
}

func (e *gitCommandError) Error() string {
	return "git command failed (exit " + strconv.Itoa(e.code) + ")"
}

func gitExitCode(err error) (int, bool) {
	var ge *gitCommandError
	if errors.As(err, &ge) {
		return ge.code, true
	}
	return 0, false
}

// baseGitEnv strips inherited Git configuration so user/agent settings cannot
// change merge behavior, and disables interactive prompts/hooks/signing.
func baseGitEnv() []string {
	out := make([]string, 0, len(os.Environ())+10)
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GIT_") || upper == "SSH_ASKPASS" {
			continue
		}
		out = append(out, item)
	}
	out = append(out,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Pipewright",
		"GIT_AUTHOR_EMAIL=workspace@pipewright.local",
		"GIT_COMMITTER_NAME=Pipewright",
		"GIT_COMMITTER_EMAIL=workspace@pipewright.local",
	)
	return out
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// prepareGitAuth resolves the repository URL and builds an environment for
// non-interactive git fetch/push. Secrets live only in child-process env or a
// 0600 temp key file; they never enter argv, URLs, logs, or errors.
func (s *Service) prepareGitAuth(ctx context.Context, p *project.Project) (string, []string, func(), error) {
	noop := func() {}
	rawURL := strings.TrimSpace(p.RepoURL)
	if rawURL == "" || strings.HasPrefix(rawURL, "-") {
		return "", nil, noop, ErrRepository
	}
	env := baseGitEnv()
	local := strings.HasPrefix(rawURL, "file://") || filepath.IsAbs(rawURL)
	if s.allowLocal && (local || gitauth.IsLocalGitAddress(rawURL)) {
		return rawURL, env, noop, nil
	}
	repoURL, err := gitauth.ResolveRepoURL(rawURL)
	if err != nil {
		return "", nil, noop, ErrRepository
	}
	if strings.TrimSpace(p.CredentialID) == "" || s.vault == nil {
		return repoURL, env, noop, nil
	}
	auth, release, err := vault.AcquireGitAuth(ctx, s.vault, p.CredentialID)
	if err != nil {
		return "", nil, noop, ErrGitAuth
	}
	cleanup := func() { release() }
	if !gitauth.IsSSH(repoURL) {
		if auth.Token == "" {
			return repoURL, env, cleanup, nil
		}
		username := gitauth.Username(repoURL, auth.Username)
		header := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+auth.Token))
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.extraHeader",
			"GIT_CONFIG_VALUE_0=Authorization: "+header,
		)
		return repoURL, env, cleanup, nil
	}
	if strings.TrimSpace(auth.Token) == "" {
		cleanup()
		return "", nil, noop, ErrGitAuth
	}
	if !strings.Contains(auth.Token, "PRIVATE KEY") {
		cleanup()
		return "", nil, noop, ErrGitAuthUnsupported
	}
	keyDir, err := os.MkdirTemp("", "pipewright-gitkey-")
	if err != nil {
		cleanup()
		return "", nil, noop, ErrGitAuth
	}
	keyPath := filepath.Join(keyDir, "id_key")
	if err := os.WriteFile(keyPath, []byte(auth.Token), 0o600); err != nil {
		_ = os.RemoveAll(keyDir)
		cleanup()
		return "", nil, noop, ErrGitAuth
	}
	sshCmd := "ssh -i " + shellQuote(keyPath) + " -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new"
	env = append(env, "GIT_SSH_COMMAND="+sshCmd)
	return repoURL, env, func() {
		_ = os.RemoveAll(keyDir)
		cleanup()
	}, nil
}

func (s *Service) git(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	bin := s.gitPath
	if strings.TrimSpace(bin) == "" {
		bin = "git"
	}
	base := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}
	cmd := exec.CommandContext(ctx, bin, append(base, args...)...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return out, ErrGitUnavailable
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return out, &gitCommandError{code: exitErr.ExitCode(), stderr: stderr.String()}
		}
		return out, err
	}
	return out, nil
}

func (s *Service) revParse(ctx context.Context, dir string, env []string, ref string) (string, bool, error) {
	out, err := s.git(ctx, dir, env, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		if errors.Is(err, ErrGitUnavailable) {
			return "", false, err
		}
		return strings.TrimSpace(string(out)), false, nil
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) != 40 {
		return "", false, ErrRepository
	}
	return sha, true, nil
}

func (s *Service) isAncestor(ctx context.Context, dir string, env []string, ancestor, descendant string) (bool, error) {
	_, err := s.git(ctx, dir, env, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrGitUnavailable) {
		return false, err
	}
	if code, ok := gitExitCode(err); ok && code == 1 {
		return false, nil
	}
	return false, ErrRepository
}

func (s *Service) conflictPaths(ctx context.Context, dir string, env []string) []string {
	out, err := s.git(ctx, dir, env, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	paths := make([]string, 0)
	for _, line := range strings.Split(string(out), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		paths = append(paths, p)
		if len(paths) >= 100 {
			break
		}
	}
	return paths
}

func (s *Service) abortMerge(ctx context.Context, dir string, env []string, pre string) {
	if _, err := s.git(ctx, dir, env, "merge", "--abort"); err == nil {
		return
	}
	_, _ = s.git(ctx, dir, env, "reset", "--hard", pre)
	_, _ = s.git(ctx, dir, env, "clean", "-fd")
}

func (s *Service) remoteHead(ctx context.Context, env []string, repoURL, branch string) (string, bool, error) {
	out, err := s.git(ctx, "", env, "ls-remote", repoURL, "refs/heads/"+branch)
	if err != nil {
		if errors.Is(err, ErrGitUnavailable) {
			return "", false, err
		}
		return "", false, ErrRepository
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == "refs/heads/"+branch && len(fields[0]) == 40 {
			return fields[0], true, nil
		}
	}
	return "", false, nil
}

// mergeIntoTest fetches all remote branches into a persistent bare cache,
// merges the selected branches into test in a disposable worktree, and pushes
// the result with force-with-lease. Any conflict aborts the local merge and
// never touches the remote.
func (s *Service) mergeIntoTest(ctx context.Context, projectID, repoURL string, env []string, branches []string) (string, string, bool, error) {
	if err := os.MkdirAll(s.cacheRoot, 0o700); err != nil {
		return "", "", false, ErrRepository
	}
	sum := sha256.Sum256([]byte(projectID))
	cacheDir := filepath.Join(s.cacheRoot, hex.EncodeToString(sum[:8])+".git")
	if _, err := os.Stat(filepath.Join(cacheDir, "HEAD")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			return "", "", false, ErrRepository
		}
		if _, err := s.git(ctx, "", env, "init", "--bare", cacheDir); err != nil {
			if errors.Is(err, ErrGitUnavailable) {
				return "", "", false, err
			}
			return "", "", false, ErrRepository
		}
	} else if err != nil {
		return "", "", false, ErrRepository
	}
	if _, err := s.git(ctx, cacheDir, env, "fetch", "--prune", "--force", repoURL, "+refs/heads/*:refs/heads/*"); err != nil {
		if errors.Is(err, ErrGitUnavailable) {
			return "", "", false, err
		}
		return "", "", false, ErrRepository
	}

	branchHeads := make([]string, len(branches))
	for i, branch := range branches {
		sha, ok, err := s.revParse(ctx, cacheDir, env, "refs/heads/"+branch)
		if err != nil {
			return "", "", false, err
		}
		if !ok {
			return "", "", false, &BranchNotFoundError{Branch: branch}
		}
		branchHeads[i] = sha
	}
	targetSha, targetExists, err := s.revParse(ctx, cacheDir, env, "refs/heads/"+TargetBranch)
	if err != nil {
		return "", "", false, err
	}

	tmpRoot, err := os.MkdirTemp(s.cacheRoot, "work-")
	if err != nil {
		return "", "", false, ErrRepository
	}
	defer func() { _ = os.RemoveAll(tmpRoot) }()
	workDir := filepath.Join(tmpRoot, "repo")
	if _, err := s.git(ctx, "", env, "clone", "--shared", "--no-checkout", "--quiet", cacheDir, workDir); err != nil {
		if errors.Is(err, ErrGitUnavailable) {
			return "", "", false, err
		}
		return "", "", false, ErrRepository
	}

	start := targetSha
	if !targetExists {
		start = branchHeads[0]
	}
	if _, err := s.git(ctx, workDir, env, "checkout", "-B", TargetBranch, start); err != nil {
		return "", "", false, ErrRepository
	}

	for i, branch := range branches {
		head := branchHeads[i]
		ancestor, err := s.isAncestor(ctx, workDir, env, head, "HEAD")
		if err != nil {
			return "", "", false, err
		}
		if ancestor {
			continue
		}
		pre, ok, err := s.revParse(ctx, workDir, env, "HEAD")
		if err != nil || !ok {
			return "", "", false, ErrRepository
		}
		_, mergeErr := s.git(ctx, workDir, env, "merge", "--no-ff", "--no-edit",
			"-m", "chore(workspace): merge "+branch+" into "+TargetBranch, head)
		if mergeErr != nil {
			if errors.Is(mergeErr, ErrGitUnavailable) {
				return "", "", false, mergeErr
			}
			paths := s.conflictPaths(ctx, workDir, env)
			s.abortMerge(ctx, workDir, env, pre)
			if len(paths) > 0 {
				return "", "", false, &ConflictError{Branch: branch, Paths: paths}
			}
			return "", "", false, ErrRepository
		}
	}

	finalSHA, ok, err := s.revParse(ctx, workDir, env, "HEAD")
	if err != nil || !ok {
		return "", "", false, ErrRepository
	}
	expectedOld := ""
	if targetExists {
		expectedOld = targetSha
	}
	changed := finalSHA != expectedOld
	if changed {
		lease := "--force-with-lease=refs/heads/" + TargetBranch + ":" + expectedOld
		if _, err := s.git(ctx, workDir, env, "push", lease, repoURL, "HEAD:refs/heads/"+TargetBranch); err != nil {
			if errors.Is(err, ErrGitUnavailable) {
				return "", "", false, err
			}
			remoteSHA, exists, lsErr := s.remoteHead(ctx, env, repoURL, TargetBranch)
			if lsErr != nil {
				return "", "", false, lsErr
			}
			if (exists && remoteSHA != expectedOld) || (!exists && expectedOld != "") || (exists && expectedOld == "") {
				return "", "", false, ErrTargetDrift
			}
			return "", "", false, ErrRepository
		}
	}
	return finalSHA, expectedOld, changed, nil
}

// BranchNotFoundError reports a selected branch missing from the remote.
type BranchNotFoundError struct{ Branch string }

func (e *BranchNotFoundError) Error() string { return "branch not found: " + e.Branch }
func (e *BranchNotFoundError) Unwrap() error { return ErrBranchNotFound }
