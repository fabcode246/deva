package detect

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/fabcode246/deva/internal/store"
)

const gitTimeout = 5 * time.Second

// git runs a git command against path with prompts disabled and a hard
// timeout, so a hung credential helper can never wedge the CLI.
func git(path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	full := append([]string{"-C", path}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
		"GCM_INTERACTIVE=never",
	)
	out, err := cmd.Output()
	return string(out), err
}

// DetectGit returns nil when path is not inside a work tree.
func DetectGit(path string) *store.GitInfo {
	if out, err := git(path, "rev-parse", "--is-inside-work-tree"); err != nil ||
		strings.TrimSpace(out) != "true" {
		return nil
	}
	g := &store.GitInfo{}

	if out, err := git(path, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		g.Branch = strings.TrimSpace(out)
	}
	if g.Branch == "" || g.Branch == "HEAD" {
		if out, err := git(path, "rev-parse", "--short", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
			g.Branch = strings.TrimSpace(out) + " detached"
		}
	}

	if out, err := git(path, "status", "--porcelain"); err == nil {
		g.Dirty = strings.TrimSpace(out) != ""
	}

	if out, err := git(path, "log", "-1", "--format=%ct%x00%s"); err == nil {
		if parts := strings.SplitN(strings.TrimSpace(out), "\x00", 2); len(parts) == 2 {
			if sec, err := strconv.ParseInt(parts[0], 10, 64); err == nil {
				g.LastCommitAt = time.Unix(sec, 0).Local()
			}
			g.LastCommit = strings.TrimSpace(parts[1])
		}
	}

	if out, err := git(path, "remote", "get-url", "origin"); err == nil {
		g.Remote = strings.TrimSpace(out)
	}
	return g
}
