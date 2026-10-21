package runtime

import (
	"encoding/json"

	"github.com/spf13/cobra"

	runtimepkg "github.com/tethux/tethux/runtime"
)

func newConfigCmd() *cobra.Command {
	var path string
	command := &cobra.Command{
		Use: "config", Short: "Validate and print the resolved runtime configuration",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			config, loadErr := runtimepkg.LoadConfig(path)
			if loadErr != nil {
				return loadErr
			}
			encoder := json.NewEncoder(command.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(config)
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Runtime TOML configuration file")
	return command
}
