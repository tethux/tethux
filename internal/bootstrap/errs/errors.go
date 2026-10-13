package errs

import (
	"errors"
	"strings"
)

var (
	ErrNotImplemented   = errors.New("bootstrap operation not implemented")
	ErrGenerateCA       = errors.New("generate CA")
	ErrMakeDir          = errors.New("make directory")
	ErrWriteFile        = errors.New("write file")
	ErrRemoveFile       = errors.New("remove file")
	ErrGenerateIdentity = errors.New("generate runtime identity")
	ErrIssueCertificate = errors.New("issue certificate")
	ErrInvalidCA        = errors.New("invalid CA")
	ErrReadFile         = errors.New("read file")
	ErrInvalidCSR       = errors.New("invalid CSR")
	ErrInvalidIdentity  = errors.New("runtime identity must be a lowercase DNS name without wildcards or IP addresses")
)

type OpError struct {
	Operation string
	Kind      error
	Target    string
	Cause     error
}

func (e *OpError) Error() string {
	parts := make([]string, 0, 4)
	for _, value := range []string{e.Operation, errorString(e.Kind), e.Target, errorString(e.Cause)} {
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, ": ")
}

func (e *OpError) Unwrap() []error {
	result := make([]error, 0, 2)
	if e.Kind != nil {
		result = append(result, e.Kind)
	}
	if e.Cause != nil {
		result = append(result, e.Cause)
	}
	return result
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func Wrap(operation string, kind error, target string, cause error) error {
	return &OpError{Operation: operation, Kind: kind, Target: target, Cause: cause}
}

func New(operation string, kind error, target string) error {
	return Wrap(operation, kind, target, nil)
}
