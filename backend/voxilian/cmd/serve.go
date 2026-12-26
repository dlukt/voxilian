package cmd

import (
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/dlukt/voxilian/internal/config"
	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/service"
	"github.com/spf13/cobra"
)

func newServeCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "serve",
		Short:        "Run one authoritative Voxilian world",
		Long:         "Serve /ws, /healthz, /readyz and /metrics on the private game listener. Run migrate up and seed first. Configure the OIDC issuer and key endpoint through --config or VOX_OIDC_ISSUER and VOX_OIDC_JWKS_URL.",
		SilenceUsage: true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return errors.New("serve accepts no positional arguments")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return err
			}
			logger, err := observe.NewLogger(cmd.ErrOrStderr(), cfg.LogLevel)
			if err != nil {
				return err
			}
			// The executable also owns diagnostics from gateway and auth
			// adapters using the package-level slog API.
			previous := slog.Default()
			slog.SetDefault(logger)
			defer slog.SetDefault(previous)
			return service.Run(ctx, cfg, cmd.ErrOrStderr())
		},
	}
}

func init() { rootCmd.AddCommand(newServeCmd()) }
