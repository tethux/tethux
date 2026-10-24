package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"

	runtimepkg "github.com/tethux/tethux/runtime"
)

func newStatusCmd() *cobra.Command {
	var path string
	var timeout time.Duration
	command := &cobra.Command{
		Use: "status <peer-id>", Short: "Query a configured peer over authenticated DRPC",
		Args: cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			config, configErr := runtimepkg.LoadConfig(path)
			if configErr != nil {
				return configErr
			}
			ctx, cancel := context.WithTimeout(command.Context(), timeout)
			defer cancel()
			status, statusErr := runtimepkg.PeerStatus(ctx, &config, args[0])
			if statusErr != nil {
				return statusErr
			}
			data, encodeErr := (protojson.MarshalOptions{Indent: "  ", UseProtoNames: true, EmitUnpopulated: true}).Marshal(status)
			if encodeErr != nil {
				return encodeErr
			}
			_, outputErr := fmt.Fprintln(command.OutOrStdout(), string(data))
			return outputErr
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Local runtime TOML configuration file")
	command.Flags().DurationVar(&timeout, "timeout", 5*time.Second, "Connection and RPC timeout")
	return command
}
