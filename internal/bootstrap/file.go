package bootstrap

import (
	"context"
	"errors"
	"os"

	"github.com/tethux/tethux/internal/bootstrap/errs"
)

type fileOutput struct {
	path string
	data []byte
	mode os.FileMode
}

func writeFiles(ctx context.Context, outputs ...fileOutput) (resultErr error) {
	created := make([]string, 0, len(outputs))
	defer func() {
		if resultErr == nil {
			return
		}
		for _, path := range created {
			if removeErr := os.Remove(path); removeErr != nil {
				resultErr = errors.Join(resultErr, errs.Wrap("clean up bootstrap", errs.ErrRemoveFile, path, removeErr))
			}
		}
	}()
	for _, output := range outputs {
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		if writeErr := writeExclusive(output.path, output.data, output.mode); writeErr != nil {
			return writeErr
		}
		created = append(created, output.path)
	}
	return ctx.Err()
}

func writeExclusive(path string, data []byte, mode os.FileMode) error {
	file, openErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) // #nosec G304 -- The CLI writes exclusively to the operator-selected bootstrap directory.
	if openErr != nil {
		return errs.Wrap("create file", errs.ErrWriteFile, path, openErr)
	}

	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if fileErr := errors.Join(writeErr, closeErr); fileErr != nil {
		resultErr := errs.Wrap("write file", errs.ErrWriteFile, path, fileErr)
		if removeErr := os.Remove(path); removeErr != nil {
			return errors.Join(resultErr, errs.Wrap("clean up file", errs.ErrRemoveFile, path, removeErr))
		}
		return resultErr
	}
	return nil
}
