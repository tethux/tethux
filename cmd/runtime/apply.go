package runtime

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"

	runtimepkg "github.com/tethux/tethux/runtime"
	"github.com/tethux/tethux/runtime/errs"
)

func newApplyCmd() *cobra.Command {
	var path string
	var timeout time.Duration
	command := &cobra.Command{
		Use: "apply <peer-id> <topology.toml>", Short: "Start a local topology on an authenticated runtime",
		Args: cobra.ExactArgs(2), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			config, configErr := runtimepkg.LoadConfig(path)
			if configErr != nil {
				return configErr
			}
			definition, readErr := os.ReadFile(args[1]) // #nosec G304 -- The CLI intentionally reads the operator-selected topology file.
			if readErr != nil {
				return errs.Wrap("read topology", errs.ErrTopology, args[1], readErr)
			}
			ctx, cancel := context.WithTimeout(command.Context(), timeout)
			defer cancel()
			response, applyErr := runtimepkg.ApplyTopology(ctx, &config, args[0], definition)
			if applyErr != nil {
				return applyErr
			}
			data, encodeErr := (protojson.MarshalOptions{Indent: "  ", UseProtoNames: true, EmitUnpopulated: true}).Marshal(response)
			if encodeErr != nil {
				return encodeErr
			}
			_, outputErr := fmt.Fprintln(command.OutOrStdout(), string(data))
			return outputErr
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Local runtime TOML configuration file")
	command.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "Connection and topology startup timeout")
	return command
}
