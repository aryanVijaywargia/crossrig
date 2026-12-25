package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skillsuite"
	"github.com/aryanvijaywargia/crossrig/internal/config"
	"github.com/aryanvijaywargia/crossrig/internal/sqlite"
)

func resetCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Delete the data file and everything in it",
		Long: `Delete $CROSSRIG_HOME/coding.db, with the sessions that Crossrig read of your coding agents
and your consent to read them. What you switched off in the setup of your agents stays off, and
Crossrig cannot bring it back after that. The WAL and shared-memory files go too, and the results
of the tests of your skills and of your instructions, and no other file: reset keeps the skill
tests themselves, the empty lock file, and the agents' own histories. reset asks first; --yes
deletes without asking, and is needed when stdin is not a terminal. It refuses while a server or
another program has the file open: stop it first. A file that is not an SQLite database goes too.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := cmd.InOrStdin()
			return runReset(cmd.Context(), in, isTerminal(in), cmd.OutOrStdout(), yes)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete without asking")
	return cmd
}

// isTerminal reports whether in is a terminal, where a person can answer reset's
// question. Another character device, such as the null device, is not one.
func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// runReset deletes the data file and its companions once the user confirms on in, a
// terminal, or with yes set. Any answer but y or yes deletes nothing.
func runReset(ctx context.Context, in io.Reader, terminal bool, out io.Writer, yes bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	path, home := cfg.DataFile(), cfg.Home
	_, err = os.Stat(path)
	hasFile := !errors.Is(err, fs.ErrNotExist)
	tests, err := skillsuite.HoldAll(home)
	if err != nil {
		return err
	}
	defer tests.Release()
	if !hasFile && !tests.HasLeftovers() {
		fmt.Fprintf(out, "Nothing to reset: %s does not exist.\n", path)
		return nil
	}
	// Before the check below: InUse can move a WAL that a crash left into the file.
	if !yes && !terminal {
		return errors.New("reset asks before it deletes, and stdin is not a terminal: " +
			"run crossrig reset --yes to delete without asking")
	}
	if hasFile {
		inUse, err := sqlite.InUse(ctx, path)
		if err != nil {
			return err
		}
		if inUse {
			return errInUse(path)
		}
	}

	if !yes {
		confirmed, err := confirmReset(in, out, path, hasFile, tests.HasLeftovers())
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(out, "Nothing deleted.")
			return nil
		}
	}

	if hasFile {
		if err := sqlite.Delete(ctx, path); err != nil {
			if errors.Is(err, sqlite.ErrInUse) {
				return errInUse(path)
			}
			return err
		}
		fmt.Fprintf(out, "Deleted %s.\n", path)
	}
	if err := coding.DeleteRepairsFolder(home); err != nil {
		return err
	}
	if err := tests.Forget(); err != nil {
		return err
	}
	if tests.HasLeftovers() {
		fmt.Fprintln(out, "Deleted the results of your tests. The skill tests themselves stay.")
	}
	return nil
}

// confirmReset asks on out whether to delete the file at path and the results of tests, and
// reads the answer from in.
func confirmReset(in io.Reader, out io.Writer, path string, hasFile, hasResults bool) (bool, error) {
	var questions []string
	if hasFile {
		size, wal, err := sqlite.Sizes(path)
		if err != nil {
			return false, err
		}
		questions = append(questions, fmt.Sprintf("%s (%s) and every session of your coding agents in it, with the way "+
			"back for what you switched off in their setup", path, byteSize(size+wal)))
	}
	if hasResults {
		questions = append(questions, "the results of the tests of your skills and instructions")
	}
	fmt.Fprintf(out, "Delete %s? This cannot be undone. [y/N] ", strings.Join(questions, ", and "))
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func errInUse(path string) error {
	return fmt.Errorf("a server or another program has %s open: stop it, then run crossrig reset again", path)
}
