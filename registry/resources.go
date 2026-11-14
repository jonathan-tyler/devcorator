// Package registryapp delivers the independent Distribution application's build resources.
package registryapp

import "embed"

// Resources contains the same context used by a direct Podman build of this directory.
//
//go:embed Containerfile config.yml data/.keep .containerignore
var Resources embed.FS
