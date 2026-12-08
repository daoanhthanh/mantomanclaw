package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nextlevelbuilder/goclaw/internal/config"
)

// routeNameRe validates --slug and --project (S4): no dots, slashes or other
// path syntax can reach the destination path.
var (
	routeNameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	routeSlugInvalid = regexp.MustCompile(`[^a-z0-9_-]+`)
)

const defaultGatewayPort = 18790

func routeCmd() *cobra.Command {
	var project, slug, baseURL, tenantSlug, teamID, title string
	var noDB bool
	cmd := &cobra.Command{
		Use:   "route <html-path>",
		Short: "Publish a local HTML file to the gateway /s/ directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(resolveConfigPath())
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}
			destName, err := publishHTML(args[0], cfg.ResolvedDataDir(), project, slug, time.Now())
			if err != nil {
				return err
			}
			if baseURL == "" {
				port := cfg.Gateway.Port
				if port == 0 {
					port = defaultGatewayPort
				}
				baseURL = fmt.Sprintf("http://localhost:%d", port)
			}
			urlPath := fmt.Sprintf("/s/diagrams/%s/%s", project, destName)
			// stdout only (S8): never logged via slog.
			fmt.Fprintf(cmd.OutOrStdout(), "Published: %s%s\n",
				strings.TrimRight(baseURL, "/"), urlPath)

			if !noDB {
				if title == "" {
					title = strings.TrimSuffix(destName, ".html")
					title = strings.ReplaceAll(title, "-", " ")
				}
				if regErr := registerDiagramInVault(cmd.Context(), cfg, registerDiagramOpts{
					srcPath:    args[0],
					vaultPath:  "diagrams/" + project + "/" + destName,
					urlPath:    urlPath,
					project:    project,
					title:      title,
					tenantSlug: tenantSlug,
					teamID:     teamID,
				}); regErr != nil {
					// Non-fatal: file is published, DB registration failed.
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: vault registration skipped: %v\n", regErr)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "default", "project subfolder ([a-z0-9_-])")
	cmd.Flags().StringVar(&slug, "slug", "", "output filename slug (default: normalized input basename)")
	cmd.Flags().StringVar(&baseURL, "base-url", "", "base URL override (default: http://localhost:<gateway.port>)")
	cmd.Flags().StringVar(&tenantSlug, "tenant", "", "tenant slug for vault registration (default: auto-detect single tenant)")
	cmd.Flags().StringVar(&teamID, "team", "", "team UUID for vault registration; omit for shared scope")
	cmd.Flags().StringVar(&title, "title", "", "diagram title (default: derived from filename)")
	cmd.Flags().BoolVar(&noDB, "no-db", false, "skip vault registration (publish file only)")
	return cmd
}

// normalizeRouteSlug derives a slug from a file basename: lowercase, invalid
// runs collapsed to "-", leading/trailing separators trimmed.
func normalizeRouteSlug(name string) string {
	s := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	s = routeSlugInvalid.ReplaceAllString(s, "-")
	return strings.Trim(s, "-_")
}

// publishHTML copies src into <dataDir>/static/diagrams/<project>/<slug>-<ts>.html
// and returns the destination file name.
func publishHTML(src, dataDir, project, slug string, now time.Time) (string, error) {
	if !routeNameRe.MatchString(project) {
		return "", fmt.Errorf("project %q is invalid: use [a-z0-9][a-z0-9_-]* only", project)
	}
	// S5/S6: resolve symlinks, then validate the real file, not the raw input.
	real, err := filepath.EvalSymlinks(src)
	if err != nil {
		return "", fmt.Errorf("source file: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("source file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("source %q is not a regular file", src)
	}
	if !strings.EqualFold(filepath.Ext(real), ".html") {
		return "", fmt.Errorf("source file must have .html extension")
	}

	if slug == "" {
		slug = normalizeRouteSlug(filepath.Base(src))
	}
	if !routeNameRe.MatchString(slug) {
		return "", fmt.Errorf("slug %q is invalid: use [a-z0-9][a-z0-9_-]* only", slug)
	}

	destDir := filepath.Join(dataDir, "static", "diagrams", project)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("create dest dir: %w", err)
	}
	destName := slug + "-" + now.Format("20060102-150405") + ".html"
	if err := copyFileExclusive(real, filepath.Join(destDir, destName)); err != nil {
		return "", fmt.Errorf("copy file: %w", err)
	}
	return destName, nil
}

// copyFileExclusive copies src to dst, refusing to clobber an existing dst.
func copyFileExclusive(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; retry or use another --slug", filepath.Base(dst))
		}
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
