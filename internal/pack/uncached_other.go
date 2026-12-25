//go:build !windows

package pack

import "io"

func openUncached(path string) (io.ReadCloser, error) { return openPlain(path) }
