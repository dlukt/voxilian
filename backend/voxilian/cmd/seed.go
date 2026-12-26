package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/config"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/spf13/cobra"
)

func newSeedCmd() *cobra.Command {
	var check, downgrade bool
	cmd := &cobra.Command{
		Use:          "seed",
		Short:        "Validate and load versioned gameplay content",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(cfgFile)
			if err != nil {
				return err
			}
			catalog, err := content.Load(cfg.SeedDataDir)
			if err != nil {
				return err
			}
			action := "validated"
			if !check {
				ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
				defer cancel()
				db := store.Database{DSN: cfg.PGDSN, RequireVerifiedTLS: cfg.Production}
				st, err := db.Open(ctx, nil)
				if err != nil {
					return err
				}
				defer st.Close()
				if err := catalog.Seed(ctx, st, downgrade); err != nil {
					return err
				}
				action = "verified"
			}
			n := catalog.Counts()
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s spells=%d skills=%d items=%d mobs=%d listings=%d\n", action, n.Spells, n.Skills, n.Items, n.Mobs, n.Listings)
			return err
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Validate files without opening a database connection")
	cmd.Flags().BoolVar(&downgrade, "allow-downgrade", false, "Permit lower versions as the catalog table owner (logged)")
	cmd.MarkFlagsMutuallyExclusive("check", "allow-downgrade")
	return cmd
}

func init() { rootCmd.AddCommand(newSeedCmd()) }
