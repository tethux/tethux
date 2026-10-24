package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
	runtimepkg "github.com/tethux/tethux/runtime"
)

func newConsoleCmd() *cobra.Command {
	var path string
	var timeout time.Duration
	command := &cobra.Command{
		Use:   "console <peer-id> <topology-id> <node-id>",
		Short: "Open a command prompt for a live Shitnet node",
		Args:  cobra.ExactArgs(3), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) (resultErr error) {
			config, configErr := runtimepkg.LoadConfig(path)
			if configErr != nil {
				return configErr
			}
			if checkErr := consoleCommand(command.Context(), &config, args, "show", timeout, command.OutOrStdout()); checkErr != nil {
				return checkErr
			}
			reader, readerErr := readline.NewFromConfig(&readline.Config{
				Prompt: args[1] + "/" + args[2] + "> ",
				Stdin:  command.InOrStdin(), Stdout: command.OutOrStdout(), Stderr: command.ErrOrStderr(),
			})
			if readerErr != nil {
				return readerErr
			}
			defer func() { resultErr = errors.Join(resultErr, reader.Close()) }()
			for {
				line, readErr := reader.Readline()
				if errors.Is(readErr, io.EOF) {
					return nil
				}
				if errors.Is(readErr, readline.ErrInterrupt) {
					continue
				}
				if readErr != nil {
					return readErr
				}
				line = strings.TrimSpace(line)
				if line == "exit" || line == "quit" {
					return nil
				}
				if line == "" {
					continue
				}
				executeErr := consoleCommand(command.Context(), &config, args, line, timeout, reader.Stdout())
				if executeErr != nil {
					if _, writeErr := fmt.Fprintln(reader.Stderr(), executeErr); writeErr != nil {
						return writeErr
					}
				}
			}
		},
	}
	command.Flags().StringVar(&path, "config", "config.toml", "Local runtime TOML configuration file")
	command.Flags().DurationVar(&timeout, "timeout", time.Minute, "Timeout for each command")
	return command
}

func consoleCommand(ctx context.Context, config *runtimepkg.Config, args []string, line string, timeout time.Duration, output io.Writer) error {
	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	commandCtx, cancel := context.WithTimeout(signalCtx, timeout)
	defer cancel()
	return runtimepkg.Exec(commandCtx, config, args[0], args[1], args[2], line, output)
}
