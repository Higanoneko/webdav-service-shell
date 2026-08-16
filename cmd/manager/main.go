// Command WebDAV-Service-Manager manages a WebDAV Service Shell deployment:
// service install/uninstall and local updates of the Shell and WebDAV
// binaries.
package main

import (
	"os"

	"github.com/Higanoneko/webdav-service-shell/internal/manager"
)

func main() {
	os.Exit(manager.Run(os.Args[1:]))
}
