package changetest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/agentsetup"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skillsuite"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
)

// Place is where the tests are on this computer. The pages and the command ask it the same, so no page offers a test that
// the command does not start.
type Place struct {
	Home   string
	Person *skilltest.Person
	// Data is the folder of Crossrig, which no run may read.
	Data string

	why       error // Why no test can start here.
	whyClaude error // Why none with Claude Code can.
	// codex has the settings of the person for Codex, or whyCodex why they can't be used. Nobody reads them before a line for
	// Codex asks for them.
	codex    *skilltest.Codex
	whyCodex error
	// apart has what skilltest.Apart said about each project.
	apart map[string]error
}

// PlaceOf reads the settings of the person. data is the folder of Crossrig.
func PlaceOf(data string) *Place {
	p := &Place{Data: data}
	if place, err := filepath.EvalSymlinks(data); err == nil { // The lock closes paths, not links to them.
		p.Data = place
	}
	home, err := os.UserHomeDir()
	if err == nil {
		p.Home, err = filepath.EvalSymlinks(home)
	}
	if err != nil {
		p.why = fmt.Errorf("%w: %w", ErrNoTest, err)
		return p
	}
	p.Person, p.whyClaude = skilltest.ReadPerson(os.Environ(), p.Home)
	return p
}

// settings reads those of the person for the agent of a change, when nobody did.
func (p *Place) settings(change *coding.SetupChange) error {
	err := p.whyClaude
	if change.Agent == agentlog.Codex {
		if p.codex == nil && p.whyCodex == nil {
			p.codex, p.whyCodex = skilltest.ReadCodex(os.Environ(), p.Home)
		}
		err = p.whyCodex
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoTest, err)
	}
	return nil
}

// lock is that of a run in a copy.
func (p *Place) lock(change *coding.SetupChange, run string) *skilltest.Lock {
	person := p.Person
	if change.Agent == agentlog.Codex {
		person = p.codex.Person
	}
	return &skilltest.Lock{Run: run, Home: p.Home, Person: person, Closed: []string{change.Project, p.Data}}
}

// runs is the folder of the copies for the test of a change.
func (p *Place) runs(change *coding.SetupChange) string {
	return skillsuite.RunsIn(p.Home, folderOf(p.Data, change))
}

// canHold finds what would stop each run of a test, before there is a copy. runs is the folder for the copies.
func (p *Place) canHold(ctx context.Context, change *coding.SetupChange, runs string) error {
	if p.why != nil {
		return p.why
	}
	if err := p.settings(change); err != nil {
		return err
	}
	project := change.Project
	for _, folder := range []string{p.Home, runs} { // The copies would have each other.
		if skilltest.IsWithin(project, folder) {
			return fmt.Errorf("%w: the project %s has %s in it", ErrNoTest, project, folder)
		}
	}
	why, isKnown := p.apart[project]
	if !isKnown {
		why = skilltest.Apart(ctx, project, p.Data)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.apart == nil {
			p.apart = map[string]error{}
		}
		p.apart[project] = why
	}
	if why != nil {
		return fmt.Errorf("%w: the copies of the project could get data of Crossrig, which is in %s: %w", ErrNoTest, p.Data, why)
	}
	lock := p.lock(change, filepath.Join(runs, "1", "copy"))
	from := project
	paused, _, err := pausedIn(folderOf(p.Data, change))
	if err != nil {
		return err
	}
	isPaused := paused != ""
	if isPaused { // It has its copies already, with the instructions and settings from its start.
		from = lock.Run
	}
	if change.Agent == agentlog.Codex {
		err = p.codex.CanHold(lock)
	} else {
		err = lock.CanHold(from)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoTest, err)
	}
	if isPaused {
		return nil
	}
	if change.Agent == agentlog.Codex {
		if err := p.codexReads(change); err != nil {
			return err
		}
	}
	if err := canBeWithout(change); err != nil && !errors.Is(err, ErrNoTest) {
		return fmt.Errorf("%w: %w", ErrNoTest, err)
	} else if err != nil {
		return err
	}
	return nil
}

// codexReads is an error when Codex does not read the line where it is, or has it from another file in each project.
func (p *Place) codexReads(change *coding.SetupChange) error {
	const other = "AGENTS.override.md"
	file := change.Edit.File
	if _, err := os.Lstat(filepath.Join(filepath.Dir(file), other)); err == nil && filepath.Base(file) != other {
		return fmt.Errorf("%w: Codex reads %s in place of %s, so it does not see the line", ErrNoTest, filepath.Join(filepath.Dir(file), other), file)
	}
	text, err := os.ReadFile(file) //nolint:gosec // G304: the instructions of the person.
	if err != nil {
		return fmt.Errorf("%w: read the file with the line: %w", ErrNoTest, err)
	}
	if most := p.codex.MostInstructions; strings.LastIndex(string(text), lineOf(change))+len(lineOf(change)) > most {
		return fmt.Errorf("%w: Codex reads only the first %d bytes of the instructions of a project, and in %s the line comes after them", ErrNoTest, most, file)
	}
	for _, name := range []string{other, "AGENTS.md"} {
		global := filepath.Join(p.codex.Home, name)
		text, err := os.ReadFile(global) //nolint:gosec // G304: as above.
		if err == nil && strings.Contains(string(text), lineOf(change)) {
			return fmt.Errorf("%w: the line is in %s too, so no run can be without it", ErrNoTest, global)
		}
	}
	return nil
}

// pausedIn is the folder of a start that has runs and no end, with how many are done, or "".
func pausedIn(folder string) (started string, done int, err error) {
	last, err := lastStart(folder)
	if err != nil || last == 0 {
		return "", 0, err
	}
	started = filepath.Join(folder, strconv.Itoa(last))
	report, why, err := endOf(started)
	if err != nil || report != nil || why != "" {
		return "", 0, err
	}
	if done, err = runsIn(started); err != nil || done == 0 {
		return "", 0, err
	}
	return started, done, nil
}

// instructionFiles are those in which Claude Code or Codex can find the line.
var instructionFiles = []string{"CLAUDE.md", "AGENTS.md", filepath.Join(".claude", "CLAUDE.md"), "CLAUDE.local.md"}

// canBeWithout tries to take the line out of copies of only the files with instructions.
func canBeWithout(change *coding.SetupChange) error {
	name, err := nameOfFile(change)
	if err != nil {
		return err
	}
	folder, err := os.MkdirTemp("", "c-")
	if err != nil {
		return fmt.Errorf("make a folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(folder) }()
	for _, file := range append([]string{name}, instructionFiles...) {
		text, err := os.ReadFile(filepath.Join(change.Project, file)) //nolint:gosec // G304: the instructions of the person.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		to := filepath.Join(folder, file)
		if err := errors.Join(err, os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, text, 0o600)); err != nil {
			return fmt.Errorf("copy %s: %w", file, err)
		}
	}
	return takeOut(change, folder, name)
}

// nameOfFile is the name in the project of the file with the line.
func nameOfFile(change *coding.SetupChange) (string, error) {
	name, err := filepath.Rel(change.Project, change.Edit.File)
	if err != nil || !filepath.IsLocal(name) {
		return "", fmt.Errorf("%w: the line is in a file outside of the project", ErrNoTest)
	}
	return name, nil
}

// takeOut takes the line out of a copy of the project. name is that of its file.
func takeOut(change *coding.SetupChange, folder, name string) error {
	undo := *change.Edit
	undo.Project, undo.File = folder, filepath.Join(folder, name)
	if err := undo.Undo(); err != nil {
		return fmt.Errorf("take the line out of the copy: %w", err)
	}
	for _, file := range instructionFiles {
		// The same line for another agent can be in its own file, and this one can read that too.
		if err := agentsetup.Advice(folder, filepath.Join(folder, file), change.Name).Undo(); err != nil {
			return fmt.Errorf("look for the line in a copy of %s: %w", file, err)
		}
		if text, err := os.ReadFile(filepath.Join(folder, file)); err == nil && strings.Contains(string(text), lineOf(change)) { //nolint:gosec // G304: in the copy.
			return fmt.Errorf("%w: the line is in %s one more time, so no run can be without it", ErrNoTest, file)
		}
	}
	return nil
}
