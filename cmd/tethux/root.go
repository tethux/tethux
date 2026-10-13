package main

import (
	"github.com/spf13/cobra"

	"github.com/tethux/tethux/cmd/bridge"
	"github.com/tethux/tethux/cmd/pki"
	"github.com/tethux/tethux/cmd/runtime"
	"github.com/tethux/tethux/cmd/topology"
	"github.com/tethux/tethux/cmd/virt"
)

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "tethux",
		Short:         "tethux cli for all components",
		SilenceErrors: true,
		Long: `A multicall CLI binary that bundles all tethux components. 
Acts as a standard subcommand suite, or dispatches directly to a 
component when invoked via a matching symlink (argv[0]).`,
	}

	cmd.AddCommand(virt.NewRootCmd(), bridge.NewRootCmd(), topology.NewRootCmd(), runtime.NewRootCmd(), pki.NewRootCmd())

	return cmd
}
