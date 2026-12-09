mod git;
mod server_ops;
mod tools;

use std::path::PathBuf;

use axum::{
    extract::{Request, State},
    http::{header, StatusCode},
    middleware::{self, Next},
    response::Response,
    Router,
};
use clap::{Parser, Subcommand};
use rmcp::{
    transport::{
        stdio,
        streamable_http_server::{session::local::LocalSessionManager, StreamableHttpServerConfig, StreamableHttpService},
    },
    ServiceExt,
};
use subtle::ConstantTimeEq;

use crate::git::Git;
use crate::tools::DeployTools;

#[derive(Parser)]
#[command(version, about = "Deploy MCP server (git + server ops)")]
struct Cli {
    /// Repository the git/deploy tools operate on.
    #[arg(long, env = "DEPLOY_REPO")]
    repo: PathBuf,

    #[command(subcommand)]
    transport: Transport,
}

#[derive(Subcommand)]
enum Transport {
    /// Serve over stdin/stdout (launched by an MCP client as a child process).
    Stdio,
    /// Serve streamable HTTP at /mcp.
    Http {
        #[arg(long, env = "DEPLOY_MCP_BIND", default_value = "127.0.0.1:8808")]
        bind: String,
        /// Bearer token required on every request. Mandatory: this server can
        /// push code and restart production.
        #[arg(long, env = "DEPLOY_MCP_TOKEN", hide_env_values = true)]
        token: String,
    },
}

async fn require_bearer(State(token): State<String>, req: Request, next: Next) -> Result<Response, StatusCode> {
    let presented = req
        .headers()
        .get(header::AUTHORIZATION)
        .and_then(|v| v.to_str().ok())
        .and_then(|v| v.strip_prefix("Bearer "))
        .unwrap_or("");
    if presented.as_bytes().ct_eq(token.as_bytes()).into() {
        Ok(next.run(req).await)
    } else {
        Err(StatusCode::UNAUTHORIZED)
    }
}

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    // Logs go to stderr: on stdio transport stdout carries the protocol.
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::try_from_default_env().unwrap_or_else(|_| "info".into()))
        .with_writer(std::io::stderr)
        .with_ansi(false)
        .init();

    let cli = Cli::parse();
    let git = Git::new(cli.repo.canonicalize()?);

    match cli.transport {
        Transport::Stdio => {
            tracing::info!(repo = %git.repo().display(), "serving on stdio");
            let service = DeployTools::new(git).serve(stdio()).await?;
            service.waiting().await?;
        }
        Transport::Http { bind, token } => {
            if token.len() < 16 {
                anyhow::bail!("DEPLOY_MCP_TOKEN must be at least 16 characters");
            }
            let repo = git.clone();
            let config = StreamableHttpServerConfig::default()
                .with_legacy_session_mode(false)
                .with_json_response(true);
            let mcp = StreamableHttpService::new(
                move || Ok(DeployTools::new(repo.clone())),
                LocalSessionManager::default().into(),
                config,
            );
            let app = Router::new()
                .route_service("/mcp", mcp)
                .layer(middleware::from_fn_with_state(token, require_bearer));

            let listener = tokio::net::TcpListener::bind(&bind).await?;
            tracing::info!(%bind, repo = %git.repo().display(), "serving streamable HTTP at /mcp");
            axum::serve(listener, app)
                .with_graceful_shutdown(async {
                    let _ = tokio::signal::ctrl_c().await;
                })
                .await?;
        }
    }
    Ok(())
}
