package helper

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// ofSystem are the folders that a server has on its PATH when the system starts it at the login, and no person chose one.
var ofSystem = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin", "/usr/games", "/usr/local/games", "/snap/bin"}

// UsePersonPath gives this process the PATH that the person has in a terminal, when it has only that of the system. The
// test of a change needs it: it looks for the go, node, pnpm and python that build and check the project. The shell of the
// person says it, as it does to Claude Code.
func UsePersonPath(ctx context.Context) {
	now := filepath.SplitList(os.Getenv("PATH"))
	if slices.ContainsFunc(now, func(folder string) bool { return !slices.Contains(ofSystem, folder) }) {
		return
	}
	shell := os.Getenv("SHELL")
	if shell == "" && runtime.GOOS == "darwin" {
		shell = "/bin/zsh"
	}
	if !filepath.IsAbs(shell) {
		return
	}
	path, err := pathOf(ctx, shell)
	if err == nil {
		err = os.Setenv("PATH", path)
	}
	if err != nil { // The test says what it does not find.
		slog.Warn("coding_no_path_of_the_shell", "err", err)
	}
}

// longestShell is how long the files of a shell can take.
var longestShell = 10 * time.Second

func pathOf(ctx context.Context, shell string) (string, error) {
	const mark = "crossrig-path:"
	ctx, stop := context.WithTimeout(ctx, longestShell)
	defer stop()
	// Most people set it in a file that only an interactive shell reads.
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", `printf '\n`+mark+`%s\n' "$PATH"`) //nolint:gosec // G204: the shell of the person.
	ownSession(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	for line := range strings.Lines(string(out)) { // The files of a shell can print too.
		if path, isIt := strings.CutPrefix(strings.TrimSpace(line), mark); isIt && path != "" {
			return path, nil
		}
	}
	return "", errors.Join(errors.New("the shell did not say its PATH"), err)
}
