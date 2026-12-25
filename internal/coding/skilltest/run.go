package skilltest

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Job is one run: one task, one side, one time.
type Job struct {
	// Claude is the program, with its full path.
	Claude string
	// Codex does the run in place of Claude Code, when it is there. Its lock is Codex.rules, and MaxTurns says nothing to it.
	Codex  *Codex
	Model  string
	Prompt string
	Lock   *Lock
	// Out is a new folder for what the run says and its settings. It is not in the copy, where the agent could
	// read it.
	Out string
	// MaxTurns and Limit each stop the run. There is no limit in dollars: with one Claude Code tells the agent at
	// each step what is left, and then a dear skill would change how the agent works in another way than by itself.
	MaxTurns int
	Limit    time.Duration
	// OnlyOpening is above 0 for a run that only has to show whether the agent opens the skill. It stops when the
	// agent opens it, changes a file or used so many other tools.
	OnlyOpening int
	// Expect says what must be true in the run for its result to count.
	Expect Expect

	// script is the address of the script that answers in place of the model, or "".
	script string
}

// errStart is for a program that the computer can't start at all.
var errStart = errors.New("start Claude Code")

// Start does one run and reads what it did. An error means that there was none: the caller must not go on with
// the next one. A run that says nothing about the skill has the reason in Broken.
func (j *Job) Start(ctx context.Context) (*Attempt, error) {
	if isIn(j.Lock.Run, j.Out) {
		return nil, fmt.Errorf("%w: the output is in the folder of the run", ErrLock)
	}
	if !j.Expect.With && len(j.Expect.Lines) == 0 {
		return nil, fmt.Errorf("%w: the skill or the change has no line by which a run shows that it saw it", ErrLock)
	}
	if j.Codex != nil {
		return j.startCodex(ctx)
	}
	if err := j.Lock.Check(); err != nil {
		return nil, err
	}
	temp, err := newTemp()
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	settings, err := j.Lock.Settings(temp)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(j.Out, 0o700); err != nil {
		return nil, fmt.Errorf("make a folder of the run: %w", err)
	}
	variables, err := j.variables(temp)
	if err != nil {
		return nil, fmt.Errorf("make the commands of the run: %w", err)
	}
	settingsName := filepath.Join(j.Out, "settings.json")
	if err := os.WriteFile(settingsName, settings, 0o600); err != nil {
		return nil, fmt.Errorf("write the settings of the run: %w", err)
	}
	watch := &watcher{r: newReading(&j.Expect), most: j.OnlyOpening}
	is, err := j.run(ctx, j.Claude, []string{
		"--print", "--model", j.Model, "--output-format", "stream-json", "--verbose",
		"--permission-mode", "dontAsk", "--strict-mcp-config", "--tools", strings.Join(tools, ","), "--settings", settingsName, "--no-session-persistence",
		"--max-turns", strconv.Itoa(j.MaxTurns), "--", j.Prompt,
	}, variables, watch)
	if err != nil {
		return nil, err
	}
	defer func() { _ = is.out.Close() }()
	attempt, err := Read(is.out, &j.Expect)
	if err != nil {
		return nil, err
	}
	if !is.sawSecret && (watch.r.costsMoney || watch.isDone) { // We stopped it.
		end := EndLooked
		if watch.r.costsMoney {
			end = ""
		}
		attempt.stopped(end)
		is.wasLate = false
	}
	j.finish(attempt, is)
	return attempt, nil
}

// ran is what is left of a program that did a run.
type ran struct {
	out  *os.File
	took time.Duration
	// sawSecret is true when a secret of the person was in the output, and wasLate when the time was over.
	sawSecret, wasLate bool
}

// run starts the program of the agent in the copy and waits for its end. The output is in Out, without the secrets of the
// person. The caller closes it. watch can be nil.
func (j *Job) run(ctx context.Context, program string, args, variables []string, watch *watcher) (_ *ran, err error) {
	out, err := os.OpenFile(filepath.Join(j.Out, "out.jsonl"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("make the output of the run: %w", err)
	}
	defer func() {
		if err != nil {
			_ = out.Close()
		}
	}()
	said, err := os.OpenFile(filepath.Join(j.Out, "err.txt"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("make the output of the run: %w", err)
	}
	defer func() { _ = said.Close() }()

	limited, stop := context.WithTimeout(ctx, j.Limit)
	defer stop()
	running, enough := context.WithCancel(limited)
	defer enough()
	safeOut, safeSaid := &hider{to: out, person: j.Lock.Person}, &hider{to: said, person: j.Lock.Person}
	if watch != nil {
		watch.to, watch.stop = out, enough
		safeOut.to = watch
	}
	cmd := exec.CommandContext(running, program, args...) //nolint:gosec // G204: the person's own agent, without a shell.
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = j.Lock.Run, variables, safeOut, safeSaid
	StopWithChildren(cmd)
	began := time.Now()
	runErr := cmd.Run()
	is := &ran{out: out, took: time.Since(began)}
	StopRest(cmd)
	if err := errors.Join(safeOut.flush(), safeSaid.flush()); err != nil {
		return nil, fmt.Errorf("write the output of the run: %w", err)
	}
	var exit *exec.ExitError
	if runErr != nil && running.Err() == nil && !errors.As(runErr, &exit) && !errors.Is(runErr, exec.ErrWaitDelay) {
		return nil, fmt.Errorf("%w: %w", errStart, runErr)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("the person stopped the test: %w", ctx.Err())
	}
	if _, err := out.Seek(0, 0); err != nil {
		return nil, fmt.Errorf("read the output of the run: %w", err)
	}
	is.sawSecret, is.wasLate = safeOut.wasThere || safeSaid.wasThere, limited.Err() != nil
	return is, nil
}

// finish adds to an attempt what its output does not say.
func (j *Job) finish(a *Attempt, is *ran) {
	a.Took = is.took
	if a.Broken == Failed && a.Why == "" {
		a.Why = lastLine(filepath.Join(j.Out, "err.txt"))
	}
	switch {
	case is.sawSecret:
		a.Broken = SawSecret
	case is.wasLate:
		a.stopped(EndTime)
	}
}

//go:embed mktemp.sh
var mktemp []byte

// needsMktemp is true where the mktemp of the system goes past TMPDIR, into a folder that is closed for a run.
var needsMktemp = runtime.GOOS == "darwin"

// variables are those of the run. They can have a file that Claude Code reads before each command. It puts our mktemp
// and the programs of the supplies first: the PATH alone does not hold, because the files of the person's shell put theirs before it.
func (j *Job) variables(temp string) ([]string, error) {
	variables, first, err := j.outside(temp)
	if err != nil {
		return nil, err
	}
	if j.script != "" {
		variables = withScript(variables, j.script, filepath.Join(j.Out, "config"))
	}
	if len(first) == 0 {
		return variables, nil
	}
	before := filepath.Join(j.Out, "before.sh")
	if err := os.WriteFile(before, []byte("export PATH=\""+strings.Join(first, ":")+":$PATH\"\n"), 0o600); err != nil {
		return nil, err
	}
	return append(variables, "CLAUDE_ENV_FILE="+before), nil
}

// outside are the variables that a run gets with each agent, and the folders whose programs come first.
func (j *Job) outside(temp string) (variables, first []string, err error) {
	variables = environment(os.Environ(), temp)
	if s := j.Lock.Supplies; s != nil {
		variables, first = append(variables, s.Variables...), append(first, s.Programs...)
		if len(s.pythons) > 0 { // The runs can't write beside its library, and would compile it at each start.
			variables = append(variables, "PYTHONPYCACHEPREFIX="+temp+"/python")
		}
	}
	if needsMktemp {
		programs := filepath.Join(temp, "bin")
		if err := os.Mkdir(programs, 0o700); err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(filepath.Join(programs, "mktemp"), mktemp, 0o700); err != nil { //nolint:gosec // G306: a program.
			return nil, nil, err
		}
		first = append(first, programs)
	}
	first = slices.DeleteFunc(first, func(folder string) bool { return !canBeRule(folder) || strings.ContainsAny(folder, "\"$`:") })
	return variables, first, nil
}

// lastLine is what a program said at its end.
func lastLine(name string) string {
	data, err := os.ReadFile(name) //nolint:gosec // G304: written above.
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return lines[len(lines)-1]
}

// newTemp makes the folder for the files that the commands of one run put away for a moment.
func newTemp() (string, error) {
	root, err := filepath.EvalSymlinks(tempRoots[0])
	if err != nil {
		return "", fmt.Errorf("make a folder of the run: %w", err)
	}
	temp, err := os.MkdirTemp(root, "c-")
	if err != nil {
		return "", fmt.Errorf("make a folder of the run: %w", err)
	}
	return temp, nil
}
