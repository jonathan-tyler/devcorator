package overlayprofiles

import (
	"context"
	"io"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

type DelegatedFailure = core.DelegatedFailure

// AdmitInstalledCLI applies the same version policy to every delegated operation.
func AdmitInstalledCLI(ctx context.Context, diagnostics io.Writer) error {
	return core.AdmitCLI(ctx, infrastructure.NativeEnvironment{Diagnostics: diagnostics})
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
	native := infrastructure.NativeEnvironment{Diagnostics: diagnostics, Output: output, Engine: request.DockerPath}

	if err := core.AdmitCLI(ctx, native); err != nil {
		return NativeUpResult{}, err
	}

	return native.ForwardUp(ctx, request)
}
