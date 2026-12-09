// Package main — git operations for deploy-mcp.
// Every call spawns git directly (no shell) with an argv vector, pinned to the
// configured repository via -C. Mirrors the semantics of the original Rust
// git.rs implementation.
package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	gitTimeout     = 120 * time.Second
	maxOutputBytes = 256 * 1024
)

// Git runs git commands inside a fixed repository directory.
type Git struct {
	repo string
}

func newGit(repo string) *Git { return &Git{repo: repo} }

// rejectOptionLike refuses values that git could parse as flags.
func rejectOptionLike(kind, v string) error {
	if v == "" || strings.HasPrefix(v, "-") || strings.ContainsAny(v, "\x00\n") {
		return fmt.Errorf("invalid %s argument: %q", kind, v)
	}
	return nil
}

func truncate(s string) string {
	if len(s) <= maxOutputBytes {
		return s
	}
	cut := maxOutputBytes
	for cut > 0 && s[cut]&0xC0 == 0x80 { // back off mid-UTF-8
		cut--
	}
	return s[:cut] + "\n... [output truncated]"
}

func (g *Git) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	argv := append([]string{"-C", g.repo}, args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")

	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr := truncate(strings.TrimSpace(string(exitErr.Stderr)))
			return "", fmt.Errorf("git failed (exit %d): %s", exitErr.ExitCode(), stderr)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("git timed out after %s", gitTimeout)
		}
		return "", fmt.Errorf("failed to spawn git: %w", err)
	}

	text := string(out)
	// git writes fetch/pull/push progress to stderr even on success — append it.
	if exitErr := (*exec.ExitError)(nil); errors.As(err, &exitErr) {
		if s := strings.TrimSpace(string(exitErr.Stderr)); s != "" {
			text += s
		}
	}
	return truncate(text), nil
}

func (g *Git) Status(ctx context.Context) (string, error) {
	return g.run(ctx, "status", "--short", "--branch")
}

func (g *Git) Log(ctx context.Context, limit uint, rev string) (string, error) {
	if limit == 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	args := []string{"log", fmt.Sprintf("-n%d", limit), "--pretty=format:%h %an %ad %s", "--date=short"}
	if rev != "" {
		if err := rejectOptionLike("rev", rev); err != nil {
			return "", err
		}
		args = append(args, rev)
	}
	return g.run(ctx, args...)
}

func (g *Git) Diff(ctx context.Context, staged bool, rev string) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	if rev != "" {
		if err := rejectOptionLike("rev", rev); err != nil {
			return "", err
		}
		args = append(args, rev)
	}
	return g.run(ctx, args...)
}

func (g *Git) Show(ctx context.Context, rev string) (string, error) {
	if err := rejectOptionLike("rev", rev); err != nil {
		return "", err
	}
	return g.run(ctx, "show", "--stat", "--pretty=fuller", rev)
}

func (g *Git) Branches(ctx context.Context) (string, error) {
	return g.run(ctx, "branch", "--all", "--verbose")
}

func (g *Git) Fetch(ctx context.Context, remote string) (string, error) {
	args := []string{"fetch", "--prune"}
	if remote != "" {
		if err := rejectOptionLike("remote", remote); err != nil {
			return "", err
		}
		args = append(args, remote)
	} else {
		args = append(args, "--all")
	}
	return g.run(ctx, args...)
}

// Pull is fast-forward only to prevent merge commits on the server checkout.
func (g *Git) Pull(ctx context.Context, remote, branch string) (string, error) {
	args := []string{"pull", "--ff-only"}
	switch {
	case remote != "" && branch != "":
		if err := rejectOptionLike("remote", remote); err != nil {
			return "", err
		}
		if err := rejectOptionLike("branch", branch); err != nil {
			return "", err
		}
		args = append(args, remote, branch)
	case remote == "" && branch == "":
		// use tracking branch
	default:
		return "", fmt.Errorf("remote and branch must be given together")
	}
	return g.run(ctx, args...)
}

func (g *Git) Checkout(ctx context.Context, branch string) (string, error) {
	if err := rejectOptionLike("branch", branch); err != nil {
		return "", err
	}
	return g.run(ctx, "checkout", branch, "--")
}

// Commit stages paths (or everything when paths is empty) then commits.
func (g *Git) Commit(ctx context.Context, message string, paths []string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", fmt.Errorf("empty commit message")
	}
	if len(paths) == 0 {
		if _, err := g.run(ctx, "add", "--all"); err != nil {
			return "", err
		}
	} else {
		for _, p := range paths {
			if err := rejectOptionLike("path", p); err != nil {
				return "", err
			}
		}
		if _, err := g.run(ctx, append([]string{"add", "--"}, paths...)...); err != nil {
			return "", err
		}
	}
	return g.run(ctx, "commit", "-m", message)
}

func (g *Git) Push(ctx context.Context, remote, branch string) (string, error) {
	args := []string{"push"}
	switch {
	case remote != "" && branch != "":
		if err := rejectOptionLike("remote", remote); err != nil {
			return "", err
		}
		if err := rejectOptionLike("branch", branch); err != nil {
			return "", err
		}
		args = append(args, remote, branch)
	case remote == "" && branch == "":
		// push to default tracking
	default:
		return "", fmt.Errorf("remote and branch must be given together")
	}
	return g.run(ctx, args...)
}
