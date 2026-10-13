package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/tethux/tethux/internal/bootstrap/errs"
)

type CAOptions struct {
	Dir string
}

type RuntimeOptions struct {
	ID  string
	Dir string
}

type IssueOptions struct {
	ID      string
	CSRPath string
	CADir   string
	OutPath string
}

func InitCA(ctx context.Context, options CAOptions) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}

	cert, genErr := generateCA(time.Now())
	if genErr != nil {
		return genErr
	}

	mkdirErr := os.MkdirAll(options.Dir, 0o700)
	if mkdirErr != nil {
		return errs.Wrap("initialize CA", errs.ErrMakeDir, options.Dir, mkdirErr)
	}

	return writeFiles(
		ctx,
		fileOutput{path: filepath.Join(options.Dir, "ca.key"), data: cert.PrivateKey, mode: 0o600},
		fileOutput{path: filepath.Join(options.Dir, "ca.crt"), data: cert.Certificate, mode: 0o644},
	)
}

func InitRuntime(ctx context.Context, options RuntimeOptions) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	identity, generateErr := generateRuntimeIdentity(options.ID)
	if generateErr != nil {
		return generateErr
	}
	if mkdirErr := os.MkdirAll(options.Dir, 0o700); mkdirErr != nil {
		return errs.Wrap("initialize runtime", errs.ErrMakeDir, options.Dir, mkdirErr)
	}
	return writeFiles(
		ctx,
		fileOutput{path: filepath.Join(options.Dir, "identity.key"), data: identity.PrivateKey, mode: 0o600},
		fileOutput{path: filepath.Join(options.Dir, "identity.csr"), data: identity.CSR, mode: 0o644},
	)
}

func IssueCertificate(ctx context.Context, options IssueOptions) error {
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	if identityErr := validateRuntimeID(options.ID); identityErr != nil {
		return identityErr
	}
	ca, caKey, loadErr := loadCA(options.CADir)
	if loadErr != nil {
		return loadErr
	}
	request, requestErr := readCSR(options.CSRPath)
	if requestErr != nil {
		return requestErr
	}
	certificate, signErr := signRuntimeCertificate(ca, caKey, request, options.ID, time.Now())
	if signErr != nil {
		return signErr
	}
	return writeFiles(ctx, fileOutput{path: options.OutPath, data: certificate, mode: 0o644})
}
