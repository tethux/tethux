package runtime

import (
	"github.com/spf13/cobra"

	"github.com/tethux/tethux/internal/bootstrap"
)

func newInitCmd() *cobra.Command {
	var options bootstrap.RuntimeOptions
	command := &cobra.Command{
		Use: "init", Short: "Initialize a runtime private key and certificate request",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			return bootstrap.InitRuntime(command.Context(), options)
		},
	}
	command.Flags().StringVar(&options.ID, "id", "", "Runtime DNS identity (required)")
	command.Flags().StringVar(&options.Dir, "dir", "./runtime", "Runtime identity directory")
	command.MarkFlagsOneRequired("id")
	return command
}
