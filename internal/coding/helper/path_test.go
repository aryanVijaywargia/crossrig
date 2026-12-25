//go:build unix

package helper

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsePersonPath(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "shell")
	require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\necho Welcome\nPATH=/opt/tools/bin:$PATH\neval \"$4\"\n"), 0o700)) //nolint:gosec // G306: a program.
	t.Setenv("SHELL", shell)

	t.Setenv("PATH", "/home/me/bin:/usr/bin:/bin")
	UsePersonPath(t.Context())
	assert.Equal(t, "/home/me/bin:/usr/bin:/bin", os.Getenv("PATH"), "somebody chose this one")

	t.Setenv("PATH", "/usr/bin:/bin")
	UsePersonPath(t.Context())
	assert.Equal(t, "/opt/tools/bin:/usr/bin:/bin", os.Getenv("PATH"))

	t.Setenv("PATH", "/usr/bin:/bin")
	require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\nexit 1\n"), 0o700)) //nolint:gosec // G306: as above.
	UsePersonPath(t.Context())
	assert.Equal(t, "/usr/bin:/bin", os.Getenv("PATH"))
}
