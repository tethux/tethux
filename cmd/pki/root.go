package pki

import (
	"github.com/spf13/cobra"

	"github.com/tethux/tethux/internal/bootstrap"
)

func NewRootCmd() *cobra.Command {
	command := &cobra.Command{
		Use: "pki", Short: "Manage an offline certificate authority",
		SilenceErrors: true,
	}
	command.AddCommand(newInitCmd(), newIssueCmd())
	return command
}

func newInitCmd() *cobra.Command {
	var options bootstrap.CAOptions
	command := &cobra.Command{
		Use: "init", Short: "Initialize an operator-owned offline CA",
		Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			return bootstrap.InitCA(command.Context(), options)
		},
	}
	command.Flags().StringVar(&options.Dir, "dir", "./pki", "CA directory for ca.key and ca.crt")
	return command
}

func newIssueCmd() *cobra.Command {
	var options bootstrap.IssueOptions
	command := &cobra.Command{
		Use: "issue <csr>", Short: "Sign a runtime CSR with the offline CA",
		Args: cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			options.CSRPath = args[0]
			return bootstrap.IssueCertificate(command.Context(), options)
		},
	}
	command.Flags().StringVar(&options.CADir, "ca-dir", "./pki", "Directory containing the signing CA key and certificate")
	command.Flags().StringVar(&options.OutPath, "out", "", "Output certificate path (required)")
	command.Flags().StringVar(&options.ID, "id", "", "Approved runtime DNS identity (required)")
	command.MarkFlagsOneRequired("out")
	command.MarkFlagsOneRequired("id")
	return command
}
