//go:build unix

package helper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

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

	// A shell that hangs ends, with what it started.
	longestShell = 300 * time.Millisecond
	t.Cleanup(func() { longestShell = 10 * time.Second })
	child := filepath.Join(t.TempDir(), "child")
	require.NoError(t, os.WriteFile(shell, []byte("#!/bin/sh\nsleep 60 &\necho $! > "+child+"\nwait\n"), 0o700)) //nolint:gosec // G306: as above.
	UsePersonPath(t.Context())
	text, err := os.ReadFile(child) //nolint:gosec // G304: of this test.
	require.NoError(t, err)
	id, err := strconv.Atoi(strings.TrimSpace(string(text)))
	require.NoError(t, err)
	assert.Eventually(t, func() bool {
		status, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", id))
		return errors.Is(syscall.Kill(id, 0), syscall.ESRCH) || err == nil && strings.Contains(string(status), ") Z ")
	}, 5*time.Second, 10*time.Millisecond)
}
