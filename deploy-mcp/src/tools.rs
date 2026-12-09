//! MCP tool surface: `git_tool` and `server_tool`.
//!
//! Each tool takes an `action` enum so the model sees two tools, not fifteen.

use rmcp::{
    handler::server::wrapper::Parameters,
    model::{CallToolResult, ContentBlock},
    schemars, tool, tool_router,
};
use serde::Deserialize;

use crate::git::Git;
use crate::server_ops;

#[derive(Clone)]
pub struct DeployTools {
    git: Git,
}

impl DeployTools {
    pub fn new(git: Git) -> Self {
        Self { git }
    }
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum GitAction {
    Status,
    Log,
    Diff,
    Show,
    Branches,
    Fetch,
    Pull,
    Checkout,
    Commit,
    Push,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct GitParams {
    /// Operation to run.
    pub action: GitAction,
    /// Revision / ref (log, diff, show).
    pub rev: Option<String>,
    /// Branch name (checkout, pull, push).
    pub branch: Option<String>,
    /// Remote name (fetch, pull, push). pull/push need remote AND branch together.
    pub remote: Option<String>,
    /// Commit message (commit).
    pub message: Option<String>,
    /// Paths to stage (commit). Empty stages everything.
    #[serde(default)]
    pub paths: Vec<String>,
    /// Max commits (log, default 20).
    pub limit: Option<u32>,
    /// Diff the index instead of the worktree (diff).
    #[serde(default)]
    pub staged: bool,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum ServerAction {
    Restart,
    ClearCache,
    /// `git pull --ff-only` then the post-deploy step.
    Deploy,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct ServerParams {
    /// Operation to run.
    pub action: ServerAction,
}

fn text(r: Result<String, impl std::fmt::Display>) -> CallToolResult {
    match r {
        Ok(s) => CallToolResult::success(vec![ContentBlock::text(s)]),
        Err(e) => CallToolResult::error(vec![ContentBlock::text(e.to_string())]),
    }
}

#[tool_router(server_handler)]
impl DeployTools {
    #[tool(description = "Git operations on the deploy repository: status, log, diff, show, \
                          branches, fetch, pull (ff-only), checkout, commit, push.")]
    async fn git_tool(&self, Parameters(p): Parameters<GitParams>) -> CallToolResult {
        let g = &self.git;
        let remote = p.remote.as_deref();
        let branch = p.branch.as_deref();
        let r = match p.action {
            GitAction::Status => g.status().await,
            GitAction::Log => g.log(p.limit.unwrap_or(20), p.rev.as_deref()).await,
            GitAction::Diff => g.diff(p.staged, p.rev.as_deref()).await,
            GitAction::Show => match p.rev.as_deref() {
                Some(r) => g.show(r).await,
                None => g.show("HEAD").await,
            },
            GitAction::Branches => g.branches().await,
            GitAction::Fetch => g.fetch(remote).await,
            GitAction::Pull => g.pull(remote, branch).await,
            GitAction::Checkout => match branch {
                Some(b) => g.checkout(b).await,
                None => Err(crate::git::GitError::InvalidArg("branch is required".into())),
            },
            GitAction::Commit => match p.message.as_deref() {
                Some(m) => g.commit(m, &p.paths).await,
                None => Err(crate::git::GitError::InvalidArg("message is required".into())),
            },
            GitAction::Push => g.push(remote, branch).await,
        };
        text(r)
    }

    #[tool(description = "Server operations: restart the server, clear caches, or deploy \
                          (git pull then post-deploy step).")]
    async fn server_tool(&self, Parameters(p): Parameters<ServerParams>) -> CallToolResult {
        let r = match p.action {
            ServerAction::Restart => server_ops::restart_server().await,
            ServerAction::ClearCache => server_ops::clear_cache().await,
            ServerAction::Deploy => server_ops::deploy(&self.git).await,
        };
        text(r)
    }
}
