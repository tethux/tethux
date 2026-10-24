package runtime

import "github.com/spf13/cobra"

func NewRootCmd() *cobra.Command {
	command := &cobra.Command{
		Use:           "runtime",
		Short:         "Manage a Tethux runtime",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(command *cobra.Command, _ []string) error {
			return command.Help()
		},
	}
	command.AddCommand(newInitCmd(), newConfigCmd(), newServeCmd(), newStatusCmd(), newApplyCmd(), newTopologiesCmd(), newExecCmd(), newConsoleCmd())
	return command
}
