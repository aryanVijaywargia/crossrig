package changetest

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/agentsetup"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

const (
	mostTurns = 60
	// mostTime is for a whole test suite too. In the first real test, 15 minutes stopped 2 of 8 runs in the middle of one.
	mostTime = 30 * time.Minute

	// rule is the number of the way in which grade judges. A change of it gets the next one: a paused test then ends, and an
	// old report says how its own runs were judged.
	rule = 2

	lockName   = "lock"
	planName   = "plan.json"
	logName    = "runs.jsonl"
	resultName = "result.json"
	overName   = "over.txt"
)

// plan is what must stay the same while a test goes on.
type plan struct {
	Rule     int       `json:"rule"`
	Model    string    `json:"model"`
	Line     string    `json:"line"`
	Requests []Request `json:"requests"`
	// Faults are those of the offer: what the sessions show can change while the test waits.
	Faults []coding.Fault `json:"faults"`
	// LeftOut are the tasks whose check could not pass.
	LeftOut []LeftOut `json:"left_out,omitempty"`
}

// Prepare gets the copies ready that the runs start from. A test that was stopped goes on with its own requests. After a
// finished one its report comes back, and isAgain starts a new one instead. No other process can use the test until Close.
func (t *Test) Prepare(ctx context.Context, isAgain bool) (*Report, error) {
	if err := t.canStart(ctx); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(t.Folder, 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of the test: %w", err)
	}
	var err error
	if t.release, err = skilltest.Hold(filepath.Join(t.Folder, lockName)); err != nil {
		return nil, err
	}
	last, err := lastStart(t.Folder)
	if err != nil {
		return nil, err
	}
	t.started = filepath.Join(t.Folder, strconv.Itoa(max(last, 1)))
	report, why, err := endOf(t.started)
	if report != nil && report.Line != t.line() {
		report, why = nil, "it was for another line"
		isAgain = true
	}
	switch {
	case err != nil:
		return nil, err
	case report != nil && !isAgain:
		return report, nil
	case why != "" && !isAgain:
		return nil, fmt.Errorf("%w: %s", skilltest.ErrOver, why)
	case report != nil, why != "":
		t.started = filepath.Join(t.Folder, strconv.Itoa(last+1))
	}
	if t.afterEnd = isAgain && (report != nil || why != ""); t.afterEnd {
		// Here every start is a new test, so this one goes on with other tasks when the last one said so.
		last, isAll, err := noStart(t.Data, t.Change)
		if err != nil {
			return nil, err
		}
		t.keepsTries = last != "" && !isAll
	}
	if err := skilltest.TakeAway(t.Runs); err != nil { // Copies from a test that was killed.
		return nil, err
	}
	return nil, t.goOn(ctx, isAgain) //nolint:nilnil // There is no report yet.
}

func (t *Test) canStart(ctx context.Context) error {
	if err := t.canHold(ctx, t.Change, t.Runs); err != nil {
		return err
	}
	if _, err := skilltest.State(ctx, t.Change.Project); err != nil {
		return fmt.Errorf("%w: the project needs Git and at least one commit: %w", ErrNoTest, err)
	}
	return nil
}

// lastStart is the number of the last start of a test, or 0.
func lastStart(folder string) (last int, err error) {
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("read the folder of the test: %w", err)
	}
	for _, entry := range entries {
		if n, err := strconv.Atoi(entry.Name()); err == nil {
			last = max(last, n)
		}
	}
	return last, nil
}

// endOf is the report of a finished start, or why it can't go on, or nothing.
func endOf(started string) (report *Report, why string, err error) {
	data, err := os.ReadFile(filepath.Join(started, resultName)) //nolint:gosec // G304: in the folder of Crossrig.
	if err == nil {
		report = &Report{}
		if json.Unmarshal(data, report) != nil || report.Verdict == nil {
			return nil, "the file with its result is damaged", nil
		}
		return report, "", nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		data, err = os.ReadFile(filepath.Join(started, overName)) //nolint:gosec // G304: as above.
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	return nil, string(data), err
}

// goOn takes the requests, the model and the copies of a start that has runs, or makes new ones. With isAgain another model
// starts a new test.
func (t *Test) goOn(ctx context.Context, isAgain bool) error {
	now := plan{Rule: rule, Model: t.Model, Line: t.line(), Requests: t.Requests, Faults: t.Faults}
	data, err := os.ReadFile(filepath.Join(t.started, planName)) //nolint:gosec // G304: in the folder of Crossrig.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the test: %w", err)
	}
	if err == nil {
		var was plan
		done, err := t.done()
		if err != nil {
			return err
		}
		isPlan := done > 0 && json.Unmarshal(data, &was) == nil
		if isPlan && isAgain && (was.Line != now.Line || was.Model != now.Model || was.Rule != rule || slices.ContainsFunc(was.Requests, func(r Request) bool { return t.isSkipped(&r) })) {
			number, err := strconv.Atoi(filepath.Base(t.started))
			if err != nil {
				return err
			}
			t.replaces, t.started, isPlan = t.started, filepath.Join(t.Folder, strconv.Itoa(number+1)), false
		}
		if isPlan {
			switch {
			case was.Line != now.Line:
				return t.over("it was for another line")
			case was.Rule != rule: // One verdict can't come from two rules.
				return t.over(whyOtherRule)
			}
			for i := range was.Requests {
				r := &was.Requests[i]
				if _, err := os.Stat(t.base(r, false)); err != nil {
					return t.over("its copies of the project are gone, or another version of Crossrig made them")
				}
				if t.isSkipped(r) {
					return fmt.Errorf("%w: the test from before has the task %s. --again starts a new one without it", ErrNoTest, r.ID())
				}
				if r.Change != "" {
					if r.text = skilltest.ChangeText(ctx, t.Change.Project, r.Change); r.text == "" {
						return t.over("one of its commits is not in the project any more")
					}
					r.files = skilltest.ChangeFiles(ctx, t.Change.Project, r.Change)
					continue
				}
				if r.text = t.prompts[r.Session]; r.text == "" {
					return t.over("the text of one of its requests is not stored any more")
				}
				r.check = t.checks[r.Session]
			}
			t.Requests, t.Faults, t.Model, t.leftOut = was.Requests, was.Faults, was.Model, was.LeftOut
			text := fmt.Sprintf("This goes on with the test from before: %d runs are done.", done)
			if was.Model != now.Model {
				text += fmt.Sprintf(" It stays with %s, because it began with that.", was.Model)
			}
			t.Say(text)
			return t.supply(ctx, t.Requests)
		}
	}
	if err := canBeWithout(t.Change); err != nil { // Nobody looked yet when a paused test was there.
		return err
	}
	if err := skilltest.TakeAway(t.started); err != nil { // From a start that did no run.
		return err
	}
	if err := os.MkdirAll(t.started, 0o700); err != nil {
		return fmt.Errorf("make the folder of the test: %w", err)
	}
	if err := t.choose(ctx, isAgain); err != nil {
		return err
	}
	now.Requests, now.LeftOut = t.Requests, t.leftOut
	if data, err = json.Marshal(&now); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(t.started, planName), data, 0o600)
}

const whyOtherRule = "another version of Crossrig judged its runs in another way"

// checksOfPaused are the checks of the requests of a test that did not come to its end.
func checksOfPaused(folder string, past *coding.Past) (map[string]string, error) {
	last, err := lastStart(folder)
	if err != nil {
		return nil, err
	}
	checks := map[string]string{}
	data, err := os.ReadFile(filepath.Join(folder, strconv.Itoa(last), planName)) //nolint:gosec // G304: in the folder of Crossrig.
	var was plan
	if err != nil || json.Unmarshal(data, &was) != nil { // Prepare says what is wrong with it.
		return checks, nil
	}
	for i := range was.Requests {
		if session := was.Requests[i].Session; session != "" {
			if checks[session], err = past.CheckOf(session); err != nil {
				return nil, err
			}
		}
	}
	return checks, nil
}

// over notes that a start can't go on.
func (t *Test) over(why string) error {
	return errors.Join(fmt.Errorf("%w: %s", skilltest.ErrOver, why), end(t.started, why), skilltest.TakeAway(t.Runs))
}

func end(started, why string) error {
	return errors.Join(os.WriteFile(filepath.Join(started, overName), []byte(why), 0o600), forget(started))
}

// forget takes away the copies that the runs of a start begin with.
func forget(started string) error {
	copies, err := filepath.Glob(filepath.Join(started, "project-*"))
	errs := append(make([]error, 0, len(copies)+1), err)
	for _, folder := range copies {
		errs = append(errs, skilltest.TakeAway(folder))
	}
	return errors.Join(errs...)
}

// key is the name of a request in the folders of the test.
func (r *Request) key() string { return hash(r.Change, r.Session) }

// base is the copy that the runs of a request start from.
func (t *Test) base(request *Request, with bool) string {
	return filepath.Join(t.started, fmt.Sprintf("project-%s-%t", request.key(), with))
}

// copyProject makes the two copies for a request. They are the same but for the line.
func (t *Test) copyProject(ctx context.Context, request *Request) error {
	without, with := t.base(request, false), t.base(request, true)
	copied, err := skilltest.CopyOld(ctx, t.Change.Project, request.Commit, without)
	if err != nil {
		return err
	}
	if len(copied.LeftOut) > 0 {
		t.sayOnce("Files that can hold a secret, or lead out of the project, are not in the copies.")
	}
	if data, isIn := skilltest.NameIn(t.Change.Project, t.Data); isIn {
		if _, err := os.Lstat(filepath.Join(without, filepath.FromSlash(data))); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: a copy of the project has the folder %s, where the data of Crossrig is", ErrNoTest, data)
		}
	}
	name, err := nameOfFile(t.Change)
	if err != nil {
		return err
	}
	if err := takeOut(t.Change, without, name); err != nil {
		return err
	}
	if _, err := skilltest.Copy(ctx, without, with, ""); err != nil {
		return err
	}
	if err := agentsetup.Advice(with, filepath.Join(with, name), t.Change.Name).Apply(); err != nil {
		return fmt.Errorf("put the line into the copy: %w", err)
	}
	// Git can ignore the file, and then it would not be in the copies of this copy.
	return skilltest.Commit(ctx, with)
}

// isAsPlanned reports whether the line is in a copy when it has to be, and only then.
func (t *Test) isAsPlanned(folder string, with bool) (bool, error) {
	name, err := filepath.Rel(t.Change.Project, t.Change.Edit.File)
	if err != nil {
		return false, err
	}
	text, err := os.ReadFile(filepath.Join(folder, name)) //nolint:gosec // G304: in the copy.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("look for the line in the copy: %w", err)
	}
	return strings.Contains(string(text), t.line()) == with, nil
}

// supply finds the packages for each request, because an older project can need others.
func (t *Test) supply(ctx context.Context, requests []Request) error {
	t.sayOnce("Getting the packages that the project needs. This can take a minute.")
	if t.supplies == nil {
		t.supplies, t.gets = map[string]*skilltest.Supplies{}, map[string][]string{}
	}
	for i := range requests {
		if i > 0 {
			t.Say(fmt.Sprintf("The packages for task %d of %d.", i+1, len(requests)))
		}
		s, err := skilltest.Supply(ctx, t.Change.Project, t.base(&requests[i], false), t.Home, t.packages(&requests[i]), "", "")
		if err != nil {
			return err
		}
		t.supplies[requests[i].key()] = s
		for _, text := range []string{join("To build and test the project the runs also get", s.About), join("What the runs do not get, on both sides", s.Missing)} {
			if text != "" {
				t.sayOnce(text)
				t.gets[requests[i].key()] = append(t.gets[requests[i].key()], text)
			}
		}
	}
	return nil
}

// packages is the folder of the packages for a request.
func (t *Test) packages(request *Request) string {
	return filepath.Join(t.Runs, hash(t.started, request.key()))
}

// sayOnce says what is true for several requests.
func (t *Test) sayOnce(text string) {
	if !slices.Contains(t.said, text) {
		t.said = append(t.said, text)
		t.Say(text)
	}
}

func join(what string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	return what + ": " + strings.Join(names, ", ") + "."
}

// Close lets other processes use the test. What Prepare made goes away when no run was done after it.
func (t *Test) Close() error {
	if t.release == nil {
		return nil
	}
	defer func() { _ = t.release() }()
	if t.started == "" {
		return nil
	}
	t.Say("Taking the copies away. This can take some seconds.")
	if done, err := t.done(); err != nil || done > 0 {
		return errors.Join(err, takeAway(t.Runs))
	}
	return takeAway(t.started, t.Runs)
}

// takeAway deletes folders of copies. It takes the folders in them at the same time, because each can have the packages of
// a project.
func takeAway(folders ...string) error {
	var all []string
	for _, folder := range folders {
		if info, err := os.Lstat(folder); err != nil || !info.IsDir() { // What a link leads to is not a copy.
			continue
		}
		in, err := os.ReadDir(folder)
		if err != nil {
			return fmt.Errorf("look into the copies: %w", err)
		}
		for _, one := range in {
			all = append(all, filepath.Join(folder, one.Name()))
		}
	}
	errs, group := make([]error, len(all)), sync.WaitGroup{}
	for i := range all {
		group.Go(func() { errs[i] = skilltest.TakeAway(all[i]) })
	}
	group.Wait()
	for _, folder := range folders {
		errs = append(errs, skilltest.TakeAway(folder))
	}
	return errors.Join(errs...)
}

// done counts the runs of this start that count.
func (t *Test) done() (n int, err error) { return runsIn(t.started) }

func runsIn(started string) (n int, err error) {
	data, err := os.ReadFile(filepath.Join(started, logName)) //nolint:gosec // G304: in the folder of Crossrig.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("read the results: %w", err)
	}
	_, results, _ := bytes.Cut(data, []byte("\n")) // The first line says which test it is.
	for line := range bytes.Lines(results) {
		var r skilltest.Result
		if json.Unmarshal(line, &r) == nil && r.Broken == "" {
			n++
		}
	}
	return n, nil
}

// Play does the runs and writes the report. After a stop it goes on where it was.
func (t *Test) Play(ctx context.Context) (*Report, error) {
	if err := t.makeReady(ctx); err != nil {
		return nil, err
	}
	before, err := skilltest.State(ctx, t.Change.Project)
	if err != nil {
		return nil, err
	}
	if t.replaces != "" { // Only now the person said yes.
		if err := end(t.replaces, "you started a new one"); err != nil {
			return nil, err
		}
	}
	names := make([]string, len(t.Requests))
	for i := range names {
		names[i] = strconv.Itoa(i + 1)
	}
	seed := sha256.Sum256([]byte(t.started))
	play := &skilltest.Plan{
		Tasks: names, Seed: uint64(seed[0])<<8 | uint64(seed[1]), AtOnce: t.AtOnce, Log: filepath.Join(t.started, logName),
		About: []string{t.Model, hash(t.line())}, Note: t.progress(), Agent: t.agent(),
	}
	results, err := play.PlayNext(ctx, t.one, func(results []skilltest.Result) (specs []skilltest.Spec) {
		_, next := verdict.Change(pairsOf(len(names), results), len(t.Faults) > 0)
		if len(results) > 0 && len(next) > 0 && next[0].Number > 1 {
			t.Say("A task went wrong with the line and right without it. Both run again, because it can be chance.")
		}
		for _, n := range next {
			specs = append(specs, skilltest.Spec{Task: names[n.Task], With: n.With, Number: n.Number})
		}
		return specs
	})
	if errors.Is(err, skilltest.ErrOver) {
		return nil, t.over(strings.TrimPrefix(err.Error(), skilltest.ErrOver.Error()+": "))
	}
	if err != nil {
		return nil, err
	}
	if after, err := skilltest.State(ctx, t.Change.Project); err == nil {
		if changed := skilltest.Changed(before, after); len(changed) > 0 {
			t.Say(fmt.Sprintf("%d files changed in your project while the test ran. The runs work in copies, so it was most likely you or another program.", len(changed)))
		}
	}
	r := t.report(results)
	data, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return nil, err
	}
	name := filepath.Join(t.started, resultName)
	if err := errors.Join(os.WriteFile(name+".half", data, 0o600), os.Rename(name+".half", name)); err != nil {
		return nil, fmt.Errorf("write the result: %w", err)
	}
	if err := errors.Join(t.noteStart(false, false), forget(t.started), skilltest.TakeAway(t.Runs)); err != nil {
		t.Say(fmt.Sprintf("Copies of the project are left: %v", err))
	}
	return r, nil
}

// progress says now and then how many runs are done.
func (t *Test) progress() func(done, of int) {
	last := time.Time{}
	return func(done, of int) {
		if t.Note != nil {
			t.Note(done, of)
			return
		}
		if done < of && time.Since(last) < 30*time.Second {
			return
		}
		last = time.Now()
		t.Say(fmt.Sprintf("%d of %d runs are done.", done, of))
	}
}

// pairsOf puts the runs of each request together. The number of a run is its place on its side.
func pairsOf(requests int, results []skilltest.Result) []verdict.ChangePair {
	pairs := make([]verdict.ChangePair, requests)
	sorted := slices.Clone(results)
	slices.SortStableFunc(sorted, func(a, b skilltest.Result) int { return cmp.Compare(a.Number, b.Number) }) //nolint:gocritic // hugeParam: a few.
	for i := range sorted {
		r := &sorted[i]
		at, err := strconv.Atoi(r.Task)
		if err != nil || at < 1 || at > requests || r.Broken != "" {
			continue
		}
		side := &pairs[at-1].Without
		if r.With {
			side = &pairs[at-1].With
		}
		*side = append(*side, verdict.ChangeRun{Right: r.Passed, Wrong: !r.Passed && !r.Unclear, Problems: r.Problems, CameUp: r.CameUp, CouldShow: r.CouldShow})
	}
	return pairs
}

// one does a run in a fresh copy and takes the copy away.
func (t *Test) one(ctx context.Context, spec skilltest.Spec) (*skilltest.Result, error) {
	number, err := strconv.Atoi(spec.Task)
	if err != nil || number < 1 || number > len(t.Requests) {
		return nil, fmt.Errorf("there is no request %s", spec.Task)
	}
	job, done, err := t.job(ctx, &t.Requests[number-1], spec.With)
	defer done()
	if err != nil {
		return nil, err
	}
	run := job.Lock.Run
	if isIt, err := t.isAsPlanned(run, spec.With); err != nil || !isIt {
		return nil, errors.Join(err, errors.New("the copy of the project does not have the instructions that this run needs, so no run was started"))
	}
	before, err := skilltest.State(ctx, run)
	if err != nil {
		return nil, err
	}
	a, err := t.Do(ctx, job)
	if err != nil {
		return nil, err
	}
	r := &skilltest.Result{
		Version: a.Version, Refused: a.Refused, Dollars: a.Dollars, Work: a.Work, End: a.End, Broken: a.Broken, Why: a.Why, Limit: a.Limit, KnowsLimit: a.KnowsLimit,
		Read: a.Tokens.Input + a.Tokens.CacheRead + a.Tokens.CacheWrite,
	}
	t.search(r, a, run)
	if r.Broken != "" || r.End != skilltest.EndDone {
		noEnd(r)
		return r, nil
	}
	after, err := skilltest.State(ctx, run)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil: // The agent damaged the Git of its copy.
		r.Unclear = true
		return r, nil //nolint:nilerr // The run is done and paid for, and only its result is not known.
	}
	if err := t.grade(ctx, r, len(skilltest.Changed(before, after)) > 0, a, &t.Requests[number-1], job); err != nil {
		return nil, err
	}
	return r, nil
}

// job makes a run in a fresh copy ready. done takes the copy away.
func (t *Test) job(ctx context.Context, request *Request, with bool) (_ *skilltest.Job, done func(), err error) {
	folder := filepath.Join(t.Runs, hash(t.started, rand.Text())) // Its name tells the agent nothing.
	done = func() { _ = skilltest.TakeAway(folder) }
	run, supplies := filepath.Join(folder, "copy"), t.supplies[request.key()]
	if _, err := skilltest.Copy(ctx, t.base(request, with), run, ""); err != nil {
		return nil, done, err
	}
	if err := supplies.Fill(ctx, run); err != nil {
		return nil, done, err
	}
	job := t.jobIn(folder)
	job.Prompt, job.MaxTurns, job.Limit, job.Lock.Supplies = request.prompt(), mostTurns, mostTime, supplies
	job.Expect = skilltest.Expect{With: with, Model: t.Model, Lines: []string{t.line()}}
	return job, done, nil
}

// jobIn is a run whose copy is in this folder.
func (t *Test) jobIn(folder string) *skilltest.Job {
	job := &skilltest.Job{Claude: t.Program, Model: t.Model, Out: filepath.Join(folder, "out"), Lock: t.lock(t.Change, filepath.Join(folder, "copy"))}
	if t.Change.Agent == agentlog.Codex {
		job.Codex = t.codex
	}
	return job
}

func (t *Test) agent() string { return t.Change.Agent.Name() }

// search looks in the calls of a run for the problem.
func (t *Test) search(r *skilltest.Result, a *skilltest.Attempt, run string) {
	isDone := a.End == skilltest.EndDone && a.Broken == ""
	r.Problems = make([]verdict.Shown, len(t.Faults))
	for _, call := range a.Calls {
		output, code := exitCode(call)
		one := &coding.FaultCall{Tool: call.Tool, Line: call.Line, File: call.File, Output: output, Failed: call.Failed, ExitCode: code}
		cameUp, couldShow := false, false
		for i := range t.Faults {
			fault := &t.Faults[i]
			is, could := fault.CameUp(one, t.Change.Project, run), fault.CouldShow(one)
			switch {
			case is:
				r.Problems[i] = verdict.Present
			case r.Problems[i] == verdict.Unknown && isDone && could:
				r.Problems[i] = verdict.Absent
			}
			if fault.Kind == string(coding.FindingUnmarked) { // For the other kinds every call could show it, so a share says nothing.
				cameUp, couldShow = cameUp || is, couldShow || is || could
			}
		}
		if cameUp {
			r.CameUp++
		}
		if couldShow {
			r.CouldShow++
		}
	}
}

// noEnd is for a run that did not come to its end. An old request can be too much for one run, which is no reason to stop
// the others, and nobody knows what would have come after our own limit.
func noEnd(r *skilltest.Result) {
	switch r.Broken {
	case skilltest.Stopped, skilltest.Refused:
		r.Broken, r.Unclear = "", true
	case "":
		r.Unclear = true
	}
}

// grade says if a run that came to its end did its work. Only the check of the task decides, in the copy of the run. What the
// agent ran itself does not: it can be the whole test suite, of which a part never works behind the lock, and it can be from
// before the last change.
func (t *Test) grade(ctx context.Context, r *skilltest.Result, hasChanged bool, a *skilltest.Attempt, request *Request, job *skilltest.Job) error {
	mayBeLock := r.Refused > 0
	if !hasChanged { // Git can ignore the file that a tool changed.
		r.Unclear = mayBeLock || slices.ContainsFunc(a.Calls, func(c *skilltest.Call) bool {
			return !c.Failed && slices.Contains([]string{"Edit", "Write", "NotebookEdit", "apply_patch"}, c.Tool)
		})
		return nil
	}
	if t.Try == nil {
		r.Unclear = true
		return nil
	}
	const times = 2 // A test can fail by chance now and then.
	for n := range times {
		again := *job
		again.Out = filepath.Join(filepath.Dir(job.Out), fmt.Sprintf("check-%d", n+1))
		why, err := t.check(ctx, request, &again)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, skilltest.ErrNotTried):
			r.Unclear = true
			return nil
		case err != nil:
			return err
		case why == nil:
			r.Passed = true
			return nil
		case why.why == Leaks: // As when the run itself shows one: the lock does not hold.
			r.Broken = skilltest.SawSecret
			return nil
		case why.why != Fails, why.isByLock, !request.Passed, mayBeLock: // The work is not the only reason that it can have.
			r.Unclear = true
			return nil
		}
	}
	return nil
}

// exitCode is that of a command. Claude Code adds it as the first line of the output of one that failed.
func exitCode(call *skilltest.Call) (output string, code *int) {
	if call.ExitCode != nil {
		return call.Output, call.ExitCode
	}
	line, rest, _ := strings.Cut(call.Output, "\n")
	number, isCode := strings.CutPrefix(line, "Exit code ")
	if n, err := strconv.Atoi(strings.TrimSpace(number)); call.Line != "" && call.Failed && isCode && err == nil {
		return rest, &n
	}
	return call.Output, nil
}

func hash(texts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(texts, "\n")))
	return fmt.Sprintf("%x", sum[:4])
}
