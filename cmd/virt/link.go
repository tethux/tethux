package virt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"github.com/spf13/cobra"
	"github.com/tethux/tethux/internal/cleanup"

	libbridge "github.com/tethux/tethux/bridge"
	libvirt "github.com/tethux/tethux/virt"
	"github.com/tethux/tethux/virt/container"
)

type linkEvent struct {
	Schema     string    `json:"schema"`
	Host       string    `json:"host"`
	Provider   string    `json:"provider"`
	Name       string    `json:"name"`
	Address    string    `json:"address"`
	Peer       string    `json:"peer,omitempty"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	DurationMS int64     `json:"duration_ms"`
	Error      string    `json:"error,omitempty"`
	Output     string    `json:"output,omitempty"`
}

func linkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link",
		Short: "connect provider-managed containers across two hosts with UDP bridges",
	}
	cmd.AddCommand(linkEndpointCmd(), linkTestCmd())
	return cmd
}

func linkEndpointCmd() *cobra.Command {
	var provider, socket, name, image, listen, remote, address, peer, hostIf, containerIf string
	var mtu int
	var session bool
	c := &cobra.Command{
		Use:   "endpoint",
		Short: "run one provider-managed container and its host UDP bridge",
		RunE: func(c *cobra.Command, _ []string) (resultErr error) {
			startedAt := time.Now().UTC()
			ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			p, providerErr := newProvider(provider, socket)
			if providerErr != nil {
				return providerErr
			}
			if deleteErr := p.Delete(ctx, name); deleteErr != nil && !errdefs.IsNotFound(deleteErr) {
				return deleteErr
			}
			if pullErr := p.Pull(ctx, image, nil); pullErr != nil {
				return pullErr
			}
			node, err := p.CreateContainer(ctx, &container.RuntimeConfig{
				NodeConfig:  libvirt.NodeConfig{Name: name},
				Image:       container.ParseImage(image),
				Cmd:         []string{"sh", "-c", "trap 'exit 0' TERM; while :; do sleep 1; done"},
				NetworkMode: "none",
				CapAdd:      []string{"NET_ADMIN", "NET_RAW"},
				Labels:      map[string]string{"io.tethux.test": "cross-host-link"},
			})
			if err != nil {
				return err
			}
			defer func() {
				cleanupCtx, cleanupCancel := cleanup.NewContext(ctx)
				defer cleanupCancel()
				resultErr = errors.Join(resultErr, p.DeleteContainer(cleanupCtx, node.ID, &client.ContainerRemoveOptions{Force: true}))
			}()
			if startErr := p.Start(ctx, node.ID); startErr != nil {
				return startErr
			}
			inspected, err := p.Inspect(ctx, node.ID, nil)
			if err != nil {
				return err
			}
			if inspected.PID == 0 {
				return errors.New("provider inspect returned no container PID")
			}
			bridge, err := libbridge.StartContainerBridge(&libbridge.ContainerBridgeOptions{
				PID:         int(inspected.PID),
				HostIf:      hostIf,
				ContainerIf: containerIf,
				Listen:      listen,
				Remote:      remote,
				MTU:         mtu,
				Immediate:   true,
			})
			if err != nil {
				return err
			}
			defer func() { resultErr = errors.Join(resultErr, bridge.Close()) }()
			if _, stderr, err := p.Exec(ctx, node.ID, []string{"ip", "addr", "add", address, "dev", containerIf}, nil, nil); err != nil {
				return fmt.Errorf("configure endpoint address (stderr %q): %w", stderr, err)
			}

			finishedAt := time.Now().UTC()
			event := linkEvent{Schema: "tethux.cross-host-link/v1", Host: localHostname(), Provider: provider, Name: name, Address: address, Peer: peer, Status: "ready", StartedAt: startedAt, FinishedAt: finishedAt, DurationMS: finishedAt.Sub(startedAt).Milliseconds()}
			if err := json.NewEncoder(os.Stdout).Encode(event); err != nil {
				return err
			}
			probe := func(target string) error {
				output, probeErr := probeLink(ctx, p, node.ID, target)
				event.Peer, event.Output = target, output
				event.FinishedAt = time.Now().UTC()
				event.DurationMS = event.FinishedAt.Sub(startedAt).Milliseconds()
				event.Status = "passed"
				if probeErr != nil {
					event.Status = "failed"
					event.Error = probeErr.Error()
				}
				return errors.Join(probeErr, json.NewEncoder(c.OutOrStdout()).Encode(event))
			}
			if session {
				return serveLinkSession(ctx, c.InOrStdin(), probe)
			}
			if peer == "" {
				<-ctx.Done()
				return nil
			}
			return probe(peer)
		},
	}
	addProviderFlags(c, &provider, &socket)
	c.Flags().StringVar(&name, "name", "tethux-cross-link", "container name")
	c.Flags().StringVar(&image, "image", "public.ecr.aws/docker/library/alpine:3.20", "container image")
	c.Flags().StringVar(&listen, "listen", "0.0.0.0:24000", "local UDP bridge address")
	c.Flags().StringVar(&remote, "remote", "", "remote UDP bridge address")
	c.Flags().StringVar(&address, "address", "10.88.0.1/24", "container interface address")
	c.Flags().StringVar(&peer, "peer", "", "optional peer IP to ping before exiting")
	c.Flags().StringVar(&hostIf, "host-if", "txcross0", "host-side veth interface")
	c.Flags().StringVar(&containerIf, "container-if", "tx0", "container-side veth interface")
	c.Flags().IntVar(&mtu, "mtu", 1500, "bridge MTU")
	c.Flags().BoolVar(&session, "session", false, "Keep the endpoint alive while processing JSON probe requests on stdin")
	_ = c.MarkFlagRequired("remote")
	return c
}

func linkTestCmd() *cobra.Command {
	var hostA, hostB, providerA, providerB, binary, image string
	c := &cobra.Command{
		Use:   "test",
		Short: "prove a container on host A can ping a container on host B",
		RunE: func(c *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(c.Context(), 2*time.Minute)
			defer cancel()
			return testLinkSessions(ctx, c.OutOrStdout(), c.ErrOrStderr(), hostA, hostB, providerA, providerB, binary, image)
		},
	}
	c.Flags().StringVar(&hostA, "host-a", "ci@10.0.0.100", "SSH host for endpoint A")
	c.Flags().StringVar(&hostB, "host-b", "ci@10.0.0.78", "SSH host for endpoint B")
	c.Flags().StringVar(&providerA, "provider-a", "docker", "container provider on host A")
	c.Flags().StringVar(&providerB, "provider-b", "podman", "container provider on host B")
	c.Flags().StringVar(&binary, "remote-binary", "tethux", "tethux binary path on both hosts")
	c.Flags().StringVar(&image, "image", "public.ecr.aws/docker/library/alpine:3.20", "container image")
	return c
}

func remoteEndpointArgs(binary, provider, name, image, listen, remote, address, peer, hostIf string) []string {
	args := []string{"sudo", "-n", "env", "PATH=/run/current-system/sw/bin:/usr/bin:/bin", binary, "virt", "link", "endpoint", "--provider", provider, "--name", name, "--image", image, "--listen", listen, "--remote", remote, "--address", address, "--host-if", hostIf}
	if peer != "" {
		args = append(args, "--peer", peer)
	}
	return args
}

func hostAddress(host string) string {
	if _, address, ok := strings.Cut(host, "@"); ok {
		return address
	}
	return host
}

func sshCommand(ctx context.Context, host string, remoteArgs []string) *osexec.Cmd {
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=/tmp/tethux-ci-known-hosts",
		host,
		shellJoin(remoteArgs),
	}
	return osexec.CommandContext(ctx, "ssh", args...) // #nosec G204 -- host and remote command are explicit CLI inputs.
}
