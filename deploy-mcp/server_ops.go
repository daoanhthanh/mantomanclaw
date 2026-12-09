package main

import "fmt"

// errNotImplemented is returned by server ops that are stubs.
// A caller can never mistake a placeholder for a successful restart/deploy.
var errNotImplemented = fmt.Errorf("not implemented")

// RestartServer restarts the application server.
//
// TODO(you): e.g. exec.Command("systemctl", "restart", "<unit>") with a timeout,
// or pm2 / docker-compose restart.
func RestartServer() (string, error) {
	return "", fmt.Errorf("restart_server: %w", errNotImplemented)
}

// ClearCache clears application caches.
//
// TODO(you): e.g. flush Redis keys, remove a cache directory, purge a CDN.
func ClearCache() (string, error) {
	return "", fmt.Errorf("clear_cache: %w", errNotImplemented)
}

// PostDeployStep runs after a git pull during deploy (build, migrate, reload…).
//
// TODO(you): the second deploy action you said you would define later.
func PostDeployStep() (string, error) {
	return "", fmt.Errorf("post_deploy_step: %w", errNotImplemented)
}
