// Package version holds the build-time version stamp shared by both
// binaries. It is injected with:
//
//	go build -ldflags "-X github.com/Higanoneko/webdav-service-shell/internal/version.Version=v1.2.3"
package version

// Version is the semantic version of the current binary. "dev" is used for
// local builds without ldflags injection.
var Version = "dev"
