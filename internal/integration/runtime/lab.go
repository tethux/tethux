// Package runtime starts CLI-owned runtime instances for integration checks.
package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/tethux/tethux/runtime/errs"
)

// Lab owns two independent runtimes and their temporary identities and state.
type Lab struct {
	Binary    string
	Dir       string
	processes []*process
}

type process struct {
	command *exec.Cmd
	done    chan struct{}
	waitErr error
	logPath string
}

// New bootstraps the real CLI and waits for mutual authenticated status requests.
func New(ctx context.Context, binary string) (lab *Lab, resultErr error) {
	absolute, pathErr := filepath.Abs(binary)
	if pathErr != nil {
		return nil, pathErr
	}
	directory, directoryErr := os.MkdirTemp("", "tx-runtime-")
	if directoryErr != nil {
		return nil, directoryErr
	}
	owned := &Lab{Binary: absolute, Dir: directory}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, owned.Close())
		}
	}()
	if _, initErr := owned.Run(ctx, "", "pki", "init", "--dir", filepath.Join(directory, "pki")); initErr != nil {
		return nil, initErr
	}
	for _, pair := range [][2]string{{"runtime-a", "runtime-b"}, {"runtime-b", "runtime-a"}} {
		id, peer := pair[0], pair[1]
		dir := filepath.Join(directory, id)
		if _, initErr := owned.Run(ctx, "", "runtime", "init", "--id", id, "--dir", dir); initErr != nil {
			return nil, initErr
		}
		if _, issueErr := owned.Run(ctx, "", "pki", "issue", filepath.Join(dir, "identity.csr"), "--id", id, "--ca-dir", filepath.Join(directory, "pki"), "--out", filepath.Join(dir, "identity.crt")); issueErr != nil {
			return nil, issueErr
		}
		ca, readErr := os.ReadFile(filepath.Join(directory, "pki", "ca.crt")) // #nosec G304 -- Owned temporary CA fixture.
		if readErr != nil {
			return nil, readErr
		}
		if writeErr := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0o600); writeErr != nil {
			return nil, writeErr
		}
		config := fmt.Sprintf("id = %q\nlisten = %q\n[peers]\n%s = %q\n", id, "runtime.sock", peer, "../"+peer+"/runtime.sock")
		if writeErr := os.WriteFile(owned.Config(id), []byte(config), 0o600); writeErr != nil {
			return nil, writeErr
		}
	}
	for _, id := range []string{"runtime-a", "runtime-b"} {
		// #nosec G204 -- The operator supplies the built CLI; arguments are fixed and owned fixture paths.
		command := exec.CommandContext(ctx, owned.Binary, "runtime", "serve", "--config", owned.Config(id))
		logPath := filepath.Join(directory, id, "serve.log")
		log, logErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 -- Owned temporary runtime log.
		if logErr != nil {
			return nil, logErr
		}
		command.Stdout, command.Stderr = log, log
		if startErr := command.Start(); startErr != nil {
			return nil, errors.Join(startErr, log.Close())
		}
		child := &process{command: command, done: make(chan struct{}), logPath: logPath}
		owned.processes = append(owned.processes, child)
		go func() { child.waitErr = errors.Join(command.Wait(), log.Close()); close(child.done) }()
	}
	readyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, pair := range [][2]string{{"runtime-a", "runtime-b"}, {"runtime-b", "runtime-a"}} {
		for {
			_, statusErr := owned.Run(readyCtx, "", "runtime", "status", pair[0], "--config", owned.Config(pair[1]), "--timeout", "1s")
			if statusErr == nil {
				break
			}
			timer := time.NewTimer(50 * time.Millisecond)
			select {
			case <-readyCtx.Done():
				timer.Stop()
				return nil, statusErr
			case <-timer.C:
			}
		}
	}
	return owned, nil
}

// Config locates an instance's generated configuration.
func (lab *Lab) Config(id string) string { return filepath.Join(lab.Dir, id, "config.toml") }

// Run executes the real CLI with optional console input.
func (lab *Lab) Run(ctx context.Context, input string, args ...string) (string, error) {
	// #nosec G204 -- The operator supplies the built CLI and structured integration arguments.
	command := exec.CommandContext(ctx, lab.Binary, args...)
	if input != "" {
		command.Stdin = strings.NewReader(input)
	}
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	output, commandErr := command.Output()
	if commandErr != nil {
		combined := string(output) + diagnostic.String()
		return combined, errs.Wrap("run runtime CLI", errs.ErrRPC, combined, commandErr)
	}
	return string(output), nil
}

// Stop joins both runtimes after SIGINT, allowing their topology cleanup to finish.
func (lab *Lab) Stop() error {
	var failures []error
	for _, child := range lab.processes {
		select {
		case <-child.done:
		default:
			if signalErr := child.command.Process.Signal(os.Interrupt); signalErr != nil && !errors.Is(signalErr, os.ErrProcessDone) {
				failures = append(failures, signalErr)
			}
			timer := time.NewTimer(10 * time.Second)
			select {
			case <-child.done:
				timer.Stop()
			case <-timer.C:
				killErr := child.command.Process.Kill()
				<-child.done
				failures = append(failures, errs.Wrap("stop runtime", errs.ErrServe, "shutdown timed out", killErr))
			}
		}
		if child.waitErr != nil {
			output, readErr := os.ReadFile(child.logPath) // #nosec G304 -- Owned temporary runtime log.
			failures = append(failures, errs.Wrap("runtime process failed", errs.ErrServe, string(output), errors.Join(child.waitErr, readErr)))
		}
	}
	lab.processes = nil
	return errors.Join(failures...)
}

// Close stops processes and removes owned fixtures.
func (lab *Lab) Close() error {
	return errors.Join(lab.Stop(), os.RemoveAll(lab.Dir))
}
