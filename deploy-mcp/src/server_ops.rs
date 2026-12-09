//! Server operations. The bodies are intentionally left for you to fill in:
//! each function returns `Err(OpError::NotImplemented)` until implemented, so a
//! caller can never mistake a placeholder for a successful restart/deploy.

use crate::git::{Git, GitError};

#[derive(Debug, thiserror::Error)]
pub enum OpError {
    #[error("{0} is not implemented yet")]
    NotImplemented(&'static str),
    #[error(transparent)]
    Git(#[from] GitError),
}

/// Restart the application server.
///
/// TODO(you): e.g. `systemctl restart <unit>`, `pm2 restart <app>` or
/// `docker compose restart <svc>`. Use `tokio::process::Command` with an argv
/// vector (no shell) and a timeout, as in `git.rs`.
pub async fn restart_server() -> Result<String, OpError> {
    Err(OpError::NotImplemented("restart_server"))
}

/// Clear application caches.
///
/// TODO(you): e.g. flush Redis keys, remove a cache directory, purge a CDN.
pub async fn clear_cache() -> Result<String, OpError> {
    Err(OpError::NotImplemented("clear_cache"))
}

/// Step that runs after `git pull` during a deploy (build, migrate, reload...).
///
/// TODO(you): the second deploy action you said you would define later.
pub async fn post_deploy_step() -> Result<String, OpError> {
    Err(OpError::NotImplemented("post_deploy_step"))
}

/// Deploy = `git pull --ff-only` followed by `post_deploy_step`.
///
/// The pull is real. If `post_deploy_step` is still unimplemented the deploy
/// reports that error after pulling, so the checkout may already have moved.
pub async fn deploy(git: &Git) -> Result<String, OpError> {
    let pulled = git.pull(None, None).await?;
    let post = post_deploy_step().await?;
    Ok(format!("{pulled}\n---\n{post}"))
}
