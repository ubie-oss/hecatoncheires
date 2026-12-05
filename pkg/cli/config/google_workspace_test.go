package config_test

import (
	"context"
	"testing"

	"github.com/m-mizutani/gt"
	"github.com/m-mizutani/hecatoncheires/pkg/cli/config"
	"github.com/urfave/cli/v3"
)

func runGoogleWorkspaceFlags(t *testing.T, args []string) *config.GoogleWorkspace {
	t.Helper()
	var g config.GoogleWorkspace
	cmd := &cli.Command{
		Name:  "test",
		Flags: g.Flags(),
		Action: func(_ context.Context, _ *cli.Command) error {
			return nil
		},
	}
	err := cmd.Run(context.Background(), append([]string{"test"}, args...))
	gt.NoError(t, err).Required()
	return &g
}

// assertGoogleWorkspaceLogAttrs reads the configuration back through LogAttrs,
// the only place the size limit is observable without building a client.
func assertGoogleWorkspaceLogAttrs(t *testing.T, g *config.GoogleWorkspace, enabled bool, maxBytes int64) {
	t.Helper()
	attrs := g.LogAttrs()
	gt.Array(t, attrs).Length(2).Required()
	gt.String(t, attrs[0].Key).Equal("enabled")
	gt.Value(t, attrs[0].Value.Bool()).Equal(enabled)
	gt.String(t, attrs[1].Key).Equal("max_bytes")
	gt.Value(t, attrs[1].Value.Int64()).Equal(maxBytes)
}

func TestGoogleWorkspaceDefaults(t *testing.T) {
	g := runGoogleWorkspaceFlags(t, nil)
	gt.Bool(t, g.IsEnabled()).False()
	assertGoogleWorkspaceLogAttrs(t, g, false, 262144)
}

func TestGoogleWorkspaceExplicitFlags(t *testing.T) {
	g := runGoogleWorkspaceFlags(t, []string{
		"--google-workspace-enabled",
		"--google-workspace-max-size=4096",
	})
	gt.Bool(t, g.IsEnabled()).True()
	assertGoogleWorkspaceLogAttrs(t, g, true, 4096)
}

func TestGoogleWorkspaceEnvVars(t *testing.T) {
	t.Setenv("HECATONCHEIRES_GOOGLE_WORKSPACE_ENABLED", "true")
	t.Setenv("HECATONCHEIRES_GOOGLE_WORKSPACE_MAX_SIZE", "8192")
	g := runGoogleWorkspaceFlags(t, nil)
	gt.Bool(t, g.IsEnabled()).True()
	assertGoogleWorkspaceLogAttrs(t, g, true, 8192)
}

func TestGoogleWorkspaceConfigure(t *testing.T) {
	t.Run("disabled yields no client and no error", func(t *testing.T) {
		g := runGoogleWorkspaceFlags(t, nil)
		client, err := g.Configure(context.Background())
		gt.NoError(t, err).Required()
		gt.Value(t, client).Nil()
	})

	// Rejected before any credential lookup, so the case needs no Application
	// Default Credentials on the machine running the test.
	t.Run("enabled with a non-positive size limit is an error", func(t *testing.T) {
		g := runGoogleWorkspaceFlags(t, []string{
			"--google-workspace-enabled",
			"--google-workspace-max-size=0",
		})
		client, err := g.Configure(context.Background())
		gt.Value(t, err).NotNil()
		gt.Value(t, client).Nil()
	})
}
