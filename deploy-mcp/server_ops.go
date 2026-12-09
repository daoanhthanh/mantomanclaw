package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	deployConfigFile = ".deploy-mcp.yaml"
	cmdTimeout       = 120 * time.Second
)

// ProjectConfig holds the per-project deploy commands loaded from .deploy-mcp.yaml.
type ProjectConfig struct {
	Restart     []string `yaml:"restart"`
	ClearCache  []string `yaml:"clear_cache"`
	PostDeploy  []string `yaml:"post_deploy"`
}

// LoadProjectConfig reads .deploy-mcp.yaml from the repo root.
// Returns an error with a helpful message when the file is missing.
func LoadProjectConfig(repoPath string) (*ProjectConfig, error) {
	cfgPath := filepath.Join(repoPath, deployConfigFile)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf(
				"%s not found in %s — create it to define restart/clear_cache/post_deploy commands",
				deployConfigFile, repoPath,
			)
		}
		return nil, fmt.Errorf("read %s: %w", cfgPath, err)
	}
	var cfg ProjectConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", cfgPath, err)
	}
	return &cfg, nil
}

// runSteps executes each command string in order. Each string is split on
// whitespace into argv (no shell) and run with a timeout. Returns the
// combined output of all steps, or the error from the first failing step.
func runSteps(ctx context.Context, repoPath string, steps []string) (string, error) {
	if len(steps) == 0 {
		return "", fmt.Errorf("no commands defined for this action in %s", deployConfigFile)
	}
	var sb strings.Builder
	for _, step := range steps {
		args := strings.Fields(step)
		if len(args) == 0 {
			continue
		}
		ctx2, cancel := context.WithTimeout(ctx, cmdTimeout)
		cmd := exec.CommandContext(ctx2, args[0], args[1:]...)
		cmd.Dir = repoPath
		out, err := cmd.CombinedOutput()
		cancel()
		sb.WriteString("$ ")
		sb.WriteString(step)
		sb.WriteByte('\n')
		if len(out) > 0 {
			sb.Write(out)
			if !strings.HasSuffix(string(out), "\n") {
				sb.WriteByte('\n')
			}
		}
		if err != nil {
			return sb.String(), fmt.Errorf("step %q failed: %w", step, err)
		}
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// RestartProject runs the restart commands for the given repo.
func RestartProject(ctx context.Context, repoPath string) (string, error) {
	cfg, err := LoadProjectConfig(repoPath)
	if err != nil {
		return "", err
	}
	return runSteps(ctx, repoPath, cfg.Restart)
}

// ClearCacheProject runs the clear_cache commands for the given repo.
func ClearCacheProject(ctx context.Context, repoPath string) (string, error) {
	cfg, err := LoadProjectConfig(repoPath)
	if err != nil {
		return "", err
	}
	return runSteps(ctx, repoPath, cfg.ClearCache)
}

// PostDeployProject runs the post_deploy commands for the given repo.
func PostDeployProject(ctx context.Context, repoPath string) (string, error) {
	cfg, err := LoadProjectConfig(repoPath)
	if err != nil {
		return "", err
	}
	return runSteps(ctx, repoPath, cfg.PostDeploy)
}
