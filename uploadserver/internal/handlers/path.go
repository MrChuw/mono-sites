package handlers

import (
	"path/filepath"
	"strings"
)

// cleanRequestPath removes traversal segments from a request-derived path.
// Cleaning "/" + p bounds ".." at the root, and trimming the leading slash
// leaves a relative path that is safe to join onto a trusted base directory.
func cleanRequestPath(p string) string {
	return strings.TrimPrefix(filepath.Clean("/"+p), "/")
}
