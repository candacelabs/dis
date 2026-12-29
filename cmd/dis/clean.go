package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove the project container, image, shell history and managed volumes",
	Long:  "Permanently delete this project's dev container, image tag, shell history and managed volumes. Works after dis down. Host files are preserved.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := mustResolveConfig()
		if err := mustCreateManager(cfg).Clean(cmd.Context()); err != nil {
			return err
		}
		fmt.Println("Cleaned dev environment for", cfg.ProjectName)
		return nil
	},
}
