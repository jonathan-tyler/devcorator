package overlayprofiles

import (
	"context"
	"io"
	"sync"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

type DelegatedFailure = core.DelegatedFailure

type cliAdmissionKey struct{}

type cliAdmission struct {
	once sync.Once
	err  error
}

// WithCLIAdmission shares one installed-CLI check across a single forwarding invocation.
func WithCLIAdmission(ctx context.Context) context.Context {
	return context.WithValue(ctx, cliAdmissionKey{}, &cliAdmission{})
}

// AdmitInstalledCLI applies the same version policy to every delegated operation.
func AdmitInstalledCLI(ctx context.Context, diagnostics io.Writer) error {
	check := func() error {
		return core.AdmitCLI(ctx, infrastructure.NativeEnvironment{Diagnostics: diagnostics}, diagnostics)
	}

	if admission, ok := ctx.Value(cliAdmissionKey{}).(*cliAdmission); ok {
		admission.once.Do(func() { admission.err = check() })
		return admission.err
	}

	return check()
}

type OverlayProfilesDefinition = core.Effective

// PrepareCommand stages a source-preserving definition for build or configuration inspection.
// The caller releases it after the delegated operation; no runtime or auth is selected here.
func PrepareCommand(ctx context.Context, request OverlayProfilesApplyRequest, diagnostics io.Writer) (OverlayProfilesDefinition, string, func(), error) {
	return (infrastructure.NativeEnvironment{Diagnostics: diagnostics}).PrepareCommand(ctx, request)
}

type NativeUpResult = core.NativeUpResult

// ApplyNative streams native up unchanged and correlates its returned identity with engine observations.
func ApplyNative(ctx context.Context, request OverlayProfilesApplyRequest, output, diagnostics io.Writer) (NativeUpResult, error) {
	if err := AdmitInstalledCLI(ctx, diagnostics); err != nil {
		return NativeUpResult{}, err
	}

	native := infrastructure.NativeEnvironment{Diagnostics: diagnostics, Output: output, Engine: request.DockerPath}

	return native.ForwardUp(ctx, request)
}
