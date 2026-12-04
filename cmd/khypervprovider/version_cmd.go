//go:build windows

package main

import (
	"github.com/spf13/cobra"

	"github.com/fireflycons/hypervcsi/internal/common"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version and exit",
	Run: func(*cobra.Command, []string) {
		common.PrintVersion()
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
