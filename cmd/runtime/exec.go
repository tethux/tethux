package runtime

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	runtimepkg "github.com/tethux/tethux/runtime"
)

func newExecCmd() *cobra.Command {
	var path string
	var timeout time.Duration
	command := &cobra.Command{
		Use:   "exec <peer-id> <topology-id> <node-id> -- <command> [args...]",
		Short: "Run a networking command on a live Shitnet node",
		Args:  cobra.MinimumNArgs(4), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			config, configErr := runtimepkg.LoadConfig(path)
			if configErr != nil {
				return configErr
			}
			signalCtx, stop := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			ctx, cancel := context.WithTimeout(signalCtx, timeout)
			defer cancel()
			return runtimepkg.Exec(ctx, &config, args[0], args[1], args[2], strings.Join(args[3:], " "), command.OutOrStdout())
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Local runtime TOML configuration file")
	command.Flags().DurationVar(&timeout, "timeout", time.Minute, "Connection and command timeout")
	return command
}
