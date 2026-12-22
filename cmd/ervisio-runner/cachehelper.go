package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/Ervisio/ErvisioRepo/internal/runner/buildcache"
)

// cacheHelperCmd is what the daemon runs in its helper container, which sees
// the folders of Docker (internal/runner/cachehelper.go): "wait" keeps the
// container up, "<store> <operation>" runs an operation on the build cache
// with JSON on both ends, "try <folder>" checks that a cache can be mounted
// in containers. It is not meant for people and not in the usage.
func cacheHelperCmd(ctx context.Context, args []string, stdout io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "wait":
		<-ctx.Done()
		return nil
	case len(args) == 2 && args[0] == "try":
		return buildcache.Try(args[1])
	case len(args) == 2:
		return buildcache.Serve(ctx, args[0], args[1], os.Stdin, stdout)
	}
	return fmt.Errorf("%w: cache-helper is for the runner itself", errUsage)
}
