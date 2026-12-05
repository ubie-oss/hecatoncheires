package config

import (
	"context"
	"log/slog"

	"github.com/m-mizutani/goerr/v2"
	googletool "github.com/m-mizutani/hecatoncheires/pkg/agent/tool/google"
	"github.com/urfave/cli/v3"
	"google.golang.org/api/option"
	htransport "google.golang.org/api/transport/http"
)

// GoogleWorkspace holds configuration for the read-only Google Docs / Sheets /
// Slides agent tools.
//
// There is no credential flag on purpose. The tools authenticate with
// Application Default Credentials — the service account attached to the
// runtime (Cloud Run, GKE Workload Identity) or the key file named by
// GOOGLE_APPLICATION_CREDENTIALS — so no key material passes through a flag or
// an environment variable owned by this application.
type GoogleWorkspace struct {
	enabled  bool
	maxBytes int
}

// Flags returns CLI flags for the Google Workspace tools.
func (g *GoogleWorkspace) Flags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{
			Name:        "google-workspace-enabled",
			Usage:       "Enable the read-only Google Docs / Sheets / Slides agent tools (authenticates with Application Default Credentials)",
			Sources:     cli.EnvVars("HECATONCHEIRES_GOOGLE_WORKSPACE_ENABLED"),
			Destination: &g.enabled,
		},
		&cli.IntFlag{
			Name:  "google-workspace-max-size",
			Usage: "Maximum size in bytes of the text one Google Workspace tool call returns to the agent",
			// 256 KiB, the same bound webfetch applies: enough for a long
			// document or a few thousand spreadsheet rows, while keeping one
			// read well under model context and cost limits.
			Value:       262144,
			Sources:     cli.EnvVars("HECATONCHEIRES_GOOGLE_WORKSPACE_MAX_SIZE"),
			Destination: &g.maxBytes,
		},
	}
}

// LogAttrs returns log attributes for the Google Workspace configuration.
func (g *GoogleWorkspace) LogAttrs() []slog.Attr {
	return []slog.Attr{
		slog.Bool("enabled", g.enabled),
		slog.Int("max_bytes", g.maxBytes),
	}
}

// IsEnabled reports whether the Google Workspace tools should be wired.
func (g *GoogleWorkspace) IsEnabled() bool {
	return g.enabled
}

// Configure builds the Google API client the agent tools read through.
// Returns nil, nil when the tools are not enabled. Returns an error when they
// are enabled but cannot be built — an invalid size limit, or no Application
// Default Credentials to authenticate with: enabling is an explicit request, so
// silently running without the tools would hide the setup mistake.
func (g *GoogleWorkspace) Configure(ctx context.Context) (googletool.Client, error) {
	if !g.enabled {
		return nil, nil
	}
	if g.maxBytes <= 0 {
		return nil, goerr.New("google-workspace-max-size must be positive", goerr.V("max_bytes", g.maxBytes))
	}

	httpClient, _, err := htransport.NewClient(ctx, option.WithScopes(googletool.ScopeDriveReadonly))
	if err != nil {
		return nil, goerr.Wrap(err, "failed to build Google API client from Application Default Credentials")
	}

	client, err := googletool.NewClient(httpClient, g.maxBytes)
	if err != nil {
		return nil, goerr.Wrap(err, "failed to build Google Workspace tool client")
	}
	return client, nil
}
