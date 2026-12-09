//! Git operations. Every call spawns `git` directly (no shell) with an argv
//! vector, pinned to the configured repository via `-C`.

use std::path::{Path, PathBuf};
use std::time::Duration;

use tokio::process::Command;
use tokio::time::timeout;

const GIT_TIMEOUT: Duration = Duration::from_secs(120);
/// Output cap so a huge diff/log cannot blow up the MCP response.
const MAX_OUTPUT_BYTES: usize = 256 * 1024;

#[derive(Debug, thiserror::Error)]
pub enum GitError {
    #[error("invalid argument: {0}")]
    InvalidArg(String),
    #[error("git failed (exit {code}): {stderr}")]
    Failed { code: i32, stderr: String },
    #[error("git timed out after {0:?}")]
    Timeout(Duration),
    #[error("failed to spawn git: {0}")]
    Spawn(#[from] std::io::Error),
}

#[derive(Clone)]
pub struct Git {
    repo: PathBuf,
}

/// Reject values that git could parse as an option (`-x`, `--upload-pack=...`).
fn reject_option_like(kind: &str, v: &str) -> Result<(), GitError> {
    if v.is_empty() || v.starts_with('-') || v.contains('\0') || v.contains('\n') {
        return Err(GitError::InvalidArg(format!("{kind} {v:?}")));
    }
    Ok(())
}

fn truncate(mut s: String) -> String {
    if s.len() > MAX_OUTPUT_BYTES {
        let mut cut = MAX_OUTPUT_BYTES;
        while !s.is_char_boundary(cut) {
            cut -= 1;
        }
        s.truncate(cut);
        s.push_str("\n... [output truncated]");
    }
    s
}

impl Git {
    pub fn new(repo: impl Into<PathBuf>) -> Self {
        Self { repo: repo.into() }
    }

    pub fn repo(&self) -> &Path {
        &self.repo
    }

    async fn run(&self, args: &[&str]) -> Result<String, GitError> {
        let mut cmd = Command::new("git");
        cmd.arg("-C")
            .arg(&self.repo)
            .args(args)
            .env("GIT_TERMINAL_PROMPT", "0") // never block on credential prompts
            .kill_on_drop(true);

        let out = timeout(GIT_TIMEOUT, cmd.output())
            .await
            .map_err(|_| GitError::Timeout(GIT_TIMEOUT))??;

        if !out.status.success() {
            return Err(GitError::Failed {
                code: out.status.code().unwrap_or(-1),
                stderr: truncate(String::from_utf8_lossy(&out.stderr).trim().to_string()),
            });
        }
        let mut text = String::from_utf8_lossy(&out.stdout).to_string();
        let err = String::from_utf8_lossy(&out.stderr);
        if !err.trim().is_empty() {
            // git writes progress (fetch/pull/push) to stderr even on success.
            text.push_str(err.trim());
        }
        Ok(truncate(text))
    }

    pub async fn status(&self) -> Result<String, GitError> {
        self.run(&["status", "--short", "--branch"]).await
    }

    pub async fn log(&self, limit: u32, rev: Option<&str>) -> Result<String, GitError> {
        let n = format!("-n{}", limit.clamp(1, 200));
        let mut args = vec!["log", &n, "--pretty=format:%h %an %ad %s", "--date=short"];
        if let Some(r) = rev {
            reject_option_like("rev", r)?;
            args.push(r);
        }
        self.run(&args).await
    }

    pub async fn diff(&self, staged: bool, rev: Option<&str>) -> Result<String, GitError> {
        let mut args = vec!["diff"];
        if staged {
            args.push("--staged");
        }
        if let Some(r) = rev {
            reject_option_like("rev", r)?;
            args.push(r);
        }
        self.run(&args).await
    }

    pub async fn show(&self, rev: &str) -> Result<String, GitError> {
        reject_option_like("rev", rev)?;
        self.run(&["show", "--stat", "--pretty=fuller", rev]).await
    }

    pub async fn branches(&self) -> Result<String, GitError> {
        self.run(&["branch", "--all", "--verbose"]).await
    }

    pub async fn fetch(&self, remote: Option<&str>) -> Result<String, GitError> {
        let mut args = vec!["fetch", "--prune"];
        if let Some(r) = remote {
            reject_option_like("remote", r)?;
            args.push(r);
        } else {
            args.push("--all");
        }
        self.run(&args).await
    }

    /// Fast-forward only: refuses to create merge commits on the server checkout.
    pub async fn pull(&self, remote: Option<&str>, branch: Option<&str>) -> Result<String, GitError> {
        let mut args = vec!["pull", "--ff-only"];
        match (remote, branch) {
            (Some(r), Some(b)) => {
                reject_option_like("remote", r)?;
                reject_option_like("branch", b)?;
                args.extend([r, b]);
            }
            (None, None) => {}
            _ => {
                return Err(GitError::InvalidArg(
                    "remote and branch must be given together".into(),
                ))
            }
        }
        self.run(&args).await
    }

    pub async fn checkout(&self, branch: &str) -> Result<String, GitError> {
        reject_option_like("branch", branch)?;
        self.run(&["checkout", branch, "--"]).await
    }

    /// Stage `paths` (or everything when empty) and commit.
    pub async fn commit(&self, message: &str, paths: &[String]) -> Result<String, GitError> {
        if message.trim().is_empty() {
            return Err(GitError::InvalidArg("empty commit message".into()));
        }
        if paths.is_empty() {
            self.run(&["add", "--all"]).await?;
        } else {
            for p in paths {
                reject_option_like("path", p)?;
            }
            let mut args = vec!["add", "--"];
            args.extend(paths.iter().map(String::as_str));
            self.run(&args).await?;
        }
        self.run(&["commit", "-m", message]).await
    }

    pub async fn push(&self, remote: Option<&str>, branch: Option<&str>) -> Result<String, GitError> {
        let mut args = vec!["push"];
        match (remote, branch) {
            (Some(r), Some(b)) => {
                reject_option_like("remote", r)?;
                reject_option_like("branch", b)?;
                args.extend([r, b]);
            }
            (None, None) => {}
            _ => {
                return Err(GitError::InvalidArg(
                    "remote and branch must be given together".into(),
                ))
            }
        }
        self.run(&args).await
    }
}
