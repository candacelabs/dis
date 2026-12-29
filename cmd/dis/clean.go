package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Remove the project container, image tag and managed volumes",
	Long:  "Permanently delete the dev container, its anonymous volumes, the project image tag and volumes labeled by dis for this project, including shell history. Works after dis down. Host files are preserved.",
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
