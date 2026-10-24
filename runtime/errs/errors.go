package errs

import "errors"

var (
	ErrNotFound    = errors.New("topology or node not found")
	ErrConsole     = errors.New("node console operation failed")
	ErrConfig      = errors.New("invalid runtime configuration")
	ErrAddress     = errors.New("invalid runtime address")
	ErrIdentity    = errors.New("invalid runtime identity")
	ErrPeer        = errors.New("peer authentication failed")
	ErrListen      = errors.New("listen for runtime connections")
	ErrServe       = errors.New("serve runtime")
	ErrRPC         = errors.New("runtime RPC failed")
	ErrTopology    = errors.New("topology operation failed")
	ErrConflict    = errors.New("topology already exists")
	ErrClosed      = errors.New("runtime manager is closed")
	ErrUnsupported = errors.New("unsupported runtime workload")
)

type OpError struct {
	Operation string
	Kind      error
	Target    string
	Cause     error
}

func (e *OpError) Error() string {
	message := e.Operation + ": " + e.Kind.Error()
	if e.Target != "" {
		message += ": " + e.Target
	}
	if e.Cause != nil {
		message += ": " + e.Cause.Error()
	}
	return message
}

func (e *OpError) Unwrap() []error {
	if e.Cause == nil {
		return []error{e.Kind}
	}
	return []error{e.Kind, e.Cause}
}

func Wrap(operation string, kind error, target string, cause error) error {
	return &OpError{Operation: operation, Kind: kind, Target: target, Cause: cause}
}

func New(operation string, kind error, target string) error {
	return Wrap(operation, kind, target, nil)
}
