package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/creack/pty"
	runtimelab "github.com/tethux/tethux/internal/integration/runtime"
	"github.com/tethux/tethux/runtime/errs"
	"golang.org/x/sys/unix"
)

type terminalSession struct {
	command      *exec.Cmd
	terminal     *os.File
	chunks       chan string
	readDone     chan struct{}
	waitDone     chan struct{}
	cancel       context.CancelFunc
	cancelReader context.CancelFunc
	readErr      error
	waitErr      error
	pending      string
}

func openTerminal(ctx context.Context, lab *runtimelab.Lab) (*terminalSession, error) {
	childCtx, cancel := context.WithCancel(ctx)
	// #nosec G204 -- The integration driver uses the operator-selected built CLI and owned config.
	command := exec.CommandContext(childCtx, lab.Binary, "runtime", "console", "runtime-a", "shitnet-pair", "a", "--config", lab.Config("runtime-b"))
	terminal, startErr := pty.Start(command)
	if startErr != nil {
		cancel()
		return nil, startErr
	}
	readerCtx, cancelReader := context.WithCancel(ctx)
	session := &terminalSession{command: command, terminal: terminal, chunks: make(chan string, 8), readDone: make(chan struct{}), waitDone: make(chan struct{}), cancel: cancel, cancelReader: cancelReader}
	go func() { session.waitErr = command.Wait(); close(session.waitDone) }()
	go func() {
		defer close(session.readDone)
		defer close(session.chunks)
		buffer := make([]byte, 4096)
		for {
			count, readErr := terminal.Read(buffer)
			if count > 0 {
				select {
				case session.chunks <- string(buffer[:count]):
				case <-readerCtx.Done():
					return
				}
			}
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) && !errors.Is(readErr, unix.EIO) && !errors.Is(readErr, os.ErrClosed) {
					session.readErr = readErr
				}
				return
			}
		}
	}()
	return session, nil
}

func (session *terminalSession) send(text string) error {
	_, writeErr := session.terminal.WriteString(text)
	return writeErr
}

func (session *terminalSession) expect(ctx context.Context, want string) error {
	for {
		// Answer the terminal cursor-position query used by readline.
		if strings.Contains(session.pending, "\x1b[6n") {
			if writeErr := session.send("\x1b[1;1R"); writeErr != nil {
				return writeErr
			}
			session.pending = strings.ReplaceAll(session.pending, "\x1b[6n", "")
		}
		if offset := strings.Index(session.pending, want); offset >= 0 {
			session.pending = session.pending[offset+len(want):]
			return nil
		}
		select {
		case text, open := <-session.chunks:
			if !open {
				return errs.New("console terminal", errs.ErrConsole, "exited waiting for "+want+": "+session.pending)
			}
			session.pending += text
			if len(session.pending) > 65536 {
				session.pending = session.pending[len(session.pending)-65536:]
			}
		case <-ctx.Done():
			return errs.Wrap("console terminal", errs.ErrConsole, "waiting for "+want+": "+session.pending, ctx.Err())
		}
	}
}

func (session *terminalSession) wait(ctx context.Context) error {
	select {
	case <-session.waitDone:
		return session.waitErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (session *terminalSession) close() error {
	session.cancelReader()
	session.cancel()
	<-session.waitDone
	closeErr := session.terminal.Close()
	<-session.readDone
	return errors.Join(closeErr, session.readErr)
}

func consoleTerminal(ctx context.Context, lab *runtimelab.Lab) (resultErr error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	session, startErr := openTerminal(ctx, lab)
	if startErr != nil {
		return startErr
	}
	defer func() { resultErr = errors.Join(resultErr, session.close()) }()
	const prompt = "shitnet-pair/a>"
	if readyErr := session.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	// Correct a typo with Backspace, then repeat it through terminal history.
	for _, input := range []string{"shox\x7fw\n", "\x1b[A\n"} {
		if sendErr := session.send(input); sendErr != nil {
			return sendErr
		}
		if outputErr := session.expect(ctx, "10.77.0.1"); outputErr != nil {
			return outputErr
		}
		if readyErr := session.expect(ctx, prompt); readyErr != nil {
			return readyErr
		}
	}
	if sendErr := session.send("ping -c 2 10.77.0.2\n"); sendErr != nil {
		return sendErr
	}
	if pingErr := session.expect(ctx, "2 packets transmitted, 2 received"); pingErr != nil {
		return pingErr
	}
	if readyErr := session.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	if sendErr := session.send("ping 10.77.0.99\n"); sendErr != nil {
		return sendErr
	}
	// Confirm the unanswered command owns the endpoint before sending terminal Ctrl+C.
	for {
		output, probeErr := lab.Run(ctx, "", "runtime", "exec", "runtime-a", "shitnet-pair", "a", "--config", lab.Config("runtime-b"), "--timeout", "1s", "--", "ping", "-c", "1", "10.77.0.2")
		if probeErr != nil && strings.Contains(output, "another ping is pending") {
			break
		}
		if probeErr != nil {
			return probeErr
		}
	}
	if sendErr := session.send("\x03"); sendErr != nil {
		return sendErr
	}
	if canceledErr := session.expect(ctx, "context canceled"); canceledErr != nil {
		return canceledErr
	}
	if readyErr := session.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	if sendErr := session.send("ping -c 1 10.77.0.2\n"); sendErr != nil {
		return sendErr
	}
	if pingErr := session.expect(ctx, "1 packets transmitted, 1 received"); pingErr != nil {
		return pingErr
	}
	if readyErr := session.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	if sendErr := session.send("arp\n"); sendErr != nil {
		return sendErr
	}
	if arpErr := session.expect(ctx, "02:00:00:00:00:02"); arpErr != nil {
		return arpErr
	}
	if readyErr := session.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	if sendErr := session.send("\x04"); sendErr != nil {
		return sendErr
	}
	if exitErr := session.wait(ctx); exitErr != nil {
		return exitErr
	}
	reattached, attachErr := openTerminal(ctx, lab)
	if attachErr != nil {
		return attachErr
	}
	defer func() { resultErr = errors.Join(resultErr, reattached.close()) }()
	if readyErr := reattached.expect(ctx, prompt); readyErr != nil {
		return readyErr
	}
	if sendErr := reattached.send("exit\n"); sendErr != nil {
		return sendErr
	}
	return reattached.wait(ctx)
}
