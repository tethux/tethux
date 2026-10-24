package virt

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os/exec"
	"strings"
	"time"

	"github.com/tethux/tethux/virt/container"
	"github.com/tethux/tethux/virt/container/errs"
)

type linkProbe struct {
	Peer string `json:"peer"`
}

func serveLinkSession(ctx context.Context, input io.Reader, probe func(string) error) error {
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		var request linkProbe
		if decodeErr := json.Unmarshal(scanner.Bytes(), &request); decodeErr != nil {
			return errs.Wrap("link", errs.ErrInvalidConfig, "probe request", decodeErr)
		}
		address, parseErr := netip.ParseAddr(request.Peer)
		if parseErr != nil || !address.Is4() {
			return errs.Wrap("link", errs.ErrInvalidConfig, request.Peer, parseErr)
		}
		if probeErr := probe(request.Peer); probeErr != nil {
			return probeErr
		}
	}
	return scanner.Err()
}

func probeLink(ctx context.Context, provider container.ContainerProvider, id, peer string) (string, error) {
	var output string
	var failure error
	for range 20 {
		stdout, stderr, execErr := provider.Exec(ctx, id, []string{"ping", "-c", "3", "-W", "1", peer}, nil, nil)
		output = string(stdout)
		if execErr == nil {
			if strings.Contains(output, "3 packets received") || strings.Contains(output, "3 received") {
				return output, nil
			}
			return output, errs.New(provider.Info().Name, errs.ErrExecFailed, "ping did not report three replies: "+output)
		}
		failure = errs.Wrap(provider.Info().Name, errs.ErrExecFailed, peer+": "+string(stderr), execErr)
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return output, errors.Join(failure, ctx.Err())
		case <-timer.C:
		}
	}
	return output, failure
}

type remoteLinkSession struct {
	command  *exec.Cmd
	input    io.WriteCloser
	events   chan linkEvent
	readDone chan struct{}
	readErr  error
	cancel   context.CancelFunc
}

func startLinkSession(ctx context.Context, host string, args []string, diagnostic io.Writer) (*remoteLinkSession, error) {
	childCtx, cancel := context.WithCancel(ctx)
	command := sshCommand(childCtx, host, append(args, "--session"))
	command.Stderr = diagnostic
	input, inputErr := command.StdinPipe()
	if inputErr != nil {
		cancel()
		return nil, inputErr
	}
	output, outputErr := command.StdoutPipe()
	if outputErr != nil {
		cancel()
		return nil, errors.Join(outputErr, input.Close())
	}
	if startErr := command.Start(); startErr != nil {
		cancel()
		return nil, errors.Join(startErr, input.Close(), output.Close())
	}
	session := &remoteLinkSession{command: command, input: input, events: make(chan linkEvent, 4), readDone: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(session.readDone)
		defer close(session.events)
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			var event linkEvent
			if decodeErr := json.Unmarshal(scanner.Bytes(), &event); decodeErr != nil {
				session.readErr = decodeErr
				break
			}
			select {
			case session.events <- event:
			case <-childCtx.Done():
				session.readErr = childCtx.Err()
			}
			if session.readErr != nil {
				break
			}
		}
		session.readErr = errors.Join(session.readErr, scanner.Err(), output.Close())
	}()
	return session, nil
}

func (session *remoteLinkSession) await(ctx context.Context, status string, output io.Writer) error {
	select {
	case event, open := <-session.events:
		if !open {
			return errs.New("link", errs.ErrExecFailed, "endpoint closed before "+status)
		}
		if encodeErr := json.NewEncoder(output).Encode(event); encodeErr != nil {
			return encodeErr
		}
		if event.Status != status {
			return errs.New("link", errs.ErrExecFailed, event.Status+": "+event.Error)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (session *remoteLinkSession) close() error {
	defer session.cancel()
	inputErr := session.input.Close()
	var waitErr error
	done := make(chan struct{})
	go func() { <-session.readDone; waitErr = session.command.Wait(); close(done) }()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		session.cancel()
		<-done
		waitErr = errors.Join(waitErr, errs.New("link", errs.ErrExecFailed, "endpoint shutdown timed out"))
	}
	return errors.Join(inputErr, session.readErr, waitErr)
}

func testLinkSessions(ctx context.Context, output, diagnostic io.Writer, hostA, hostB, providerA, providerB, binary, image string) (resultErr error) {
	aArgs := remoteEndpointArgs(binary, providerA, "tethux-cross-a", image, "0.0.0.0:24000", hostAddress(hostB)+":24000", "10.88.0.1/24", "10.88.0.2", "txcrossa")
	bArgs := remoteEndpointArgs(binary, providerB, "tethux-cross-b", image, "0.0.0.0:24000", hostAddress(hostA)+":24000", "10.88.0.2/24", "10.88.0.1", "txcrossb")
	a, startErr := startLinkSession(ctx, hostA, aArgs, diagnostic)
	if startErr != nil {
		return startErr
	}
	defer func() { resultErr = errors.Join(resultErr, a.close()) }()
	b, otherErr := startLinkSession(ctx, hostB, bArgs, diagnostic)
	if otherErr != nil {
		return otherErr
	}
	defer func() { resultErr = errors.Join(resultErr, b.close()) }()
	if readyErr := a.await(ctx, "ready", output); readyErr != nil {
		return readyErr
	}
	if readyErr := b.await(ctx, "ready", output); readyErr != nil {
		return readyErr
	}
	for _, probe := range []struct {
		session *remoteLinkSession
		peer    string
	}{{a, "10.88.0.2"}, {b, "10.88.0.1"}} {
		if sendErr := json.NewEncoder(probe.session.input).Encode(linkProbe{Peer: probe.peer}); sendErr != nil {
			return sendErr
		}
		if probeErr := probe.session.await(ctx, "passed", output); probeErr != nil {
			return probeErr
		}
	}
	return nil
}
