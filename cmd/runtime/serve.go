package runtime

import (
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	runtimepkg "github.com/tethux/tethux/runtime"
)

func newServeCmd() *cobra.Command {
	var path string
	command := &cobra.Command{
		Use: "serve", Short: "Serve authenticated runtime RPCs",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) (resultErr error) {
			config, configErr := runtimepkg.LoadConfig(path)
			if configErr != nil {
				return configErr
			}
			ctx, stop := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			server, serverErr := runtimepkg.NewServer(ctx, &config)
			if serverErr != nil {
				return serverErr
			}
			defer func() { resultErr = errors.Join(resultErr, server.Close()) }()
			return server.Serve(ctx)
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Runtime TOML configuration file")
	return command
}
