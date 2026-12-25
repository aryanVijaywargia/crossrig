package changetest

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

var (
	// ErrOneRuns reports that a test runs already. There is one at a time, because all use the same limit of the plan.
	ErrOneRuns = errors.New("a test of a change runs already")
	// ErrMoreRuns reports that the test can take more runs than the person agreed to.
	ErrMoreRuns = errors.New("the test takes more runs than before")
	// ErrNotWaiting reports that no test waits for a yes.
	ErrNotWaiting = errors.New("no test waits for a yes")
)

// Phase is what a test in the background does now.
type Phase string

// The phases, as in the contract.
const (
	// Checking tries the checks of the tasks. It asks no model.
	Checking Phase = "checking"
	// Asking waits for a yes, because the tasks that are left will most likely not show the problem.
	Asking Phase = "asking"
	// Running does the runs.
	Running Phase = "running"
	// Stopping takes the copies away after a stop.
	Stopping Phase = "stopping"
)

// Working is a test that a server does in the background.
type Working struct {
	Phase     Phase
	StartedAt time.Time
	Model     string
	Requests  []Request
	// Unseen is Offer.Unseen.
	Unseen string
	// Says is the last line about a step.
	Says string
	// Done and Of count the runs, and are 0 before the first one.
	Done, Of int

	change string
	// promised is true when the page said that the runs can show the problem.
	promised bool
	// isGone is true when the line went out of its file.
	isGone bool
	stop   context.CancelFunc
	yes    chan struct{}
	ended  chan struct{}
}

// Agreed is what the page said before the person started a test.
type Agreed struct {
	// MostRuns is the number of runs that it can take.
	MostRuns int
	// ShowsProblem is false when the page said that the runs will most likely not show the problem.
	ShowsProblem bool
	// Again starts a new test after a finished one. The person can't have seen the result of one in a terminal.
	Again bool
}

// problem says why a start came to no result.
type problem struct {
	text, folder string
	at           time.Time
}

// isOld is true when a terminal or another Crossrig did something in the test since then, so the files say it better.
func (p *problem) isOld() bool {
	files, _ := filepath.Glob(filepath.Join(p.folder, "*", "*")) // The pattern is right, and that is all it can say.
	for _, name := range append(files, filepath.Join(p.folder, startName)) {
		if info, err := os.Lstat(name); err == nil && !info.IsDir() && info.ModTime().After(p.at) {
			return true
		}
	}
	return false
}

// lookEvery is how often a test looks if its line is still there.
const lookEvery = 5 * time.Second

// Service does tests for the pages, one at a time. What a test came to is in the files, as after one in a terminal, so it
// goes on there and the other way round.
type Service struct {
	section *coding.Service
	// use gives a test its agent.
	use       func(context.Context, *Test) error
	lookEvery time.Duration

	mu      sync.Mutex
	working *Working
	// problems say why the last start came to no result, by the id of the change, when the files do not say it.
	problems map[string]problem
	closed   bool
}

// NewService returns the tests for the lines in this section. use gives each test its agent, such as with Test.UseClaude.
func NewService(section *coding.Service, use func(context.Context, *Test) error) *Service {
	return &Service{section: section, use: use, lookEvery: lookEvery, problems: map[string]problem{}}
}

// Now returns the test of a change that is going on, or nil, and why the last one ended without a result.
func (s *Service) Now(change string) (working *Working, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working != nil && s.working.change == change {
		is := *s.working
		return &is, ""
	}
	last, isThere := s.problems[change]
	if isThere && last.isOld() {
		delete(s.problems, change)
		return nil, ""
	}
	return nil, last.text
}

// Start does the test of a change in the background, or goes on with it.
func (s *Service) Start(ctx context.Context, id string, agreed Agreed) error {
	working, stop := context.WithCancel(context.WithoutCancel(ctx)) // It goes on after the request.
	is := &Working{
		Phase: Checking, StartedAt: time.Now(), change: id, promised: agreed.ShowsProblem,
		stop: stop, yes: make(chan struct{}, 1), ended: make(chan struct{}),
	}
	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		stop()
		return context.Canceled
	case s.working != nil:
		s.mu.Unlock()
		stop()
		return ErrOneRuns
	}
	s.working = is // The look for the tasks can take seconds, and nobody has to wait for it to read Now.
	s.mu.Unlock()

	t, isNew, err := s.open(ctx, is, agreed)
	if err != nil {
		s.end(is, problem{})
		return err
	}
	go s.watch(working, is, t)
	go func() {
		why := s.run(working, is, t, isNew)
		s.end(is, problem{text: why, folder: t.Folder, at: time.Now()})
	}()
	return nil
}

func (s *Service) end(is *Working, why problem) {
	is.stop()
	s.mu.Lock()
	s.working = nil
	delete(s.problems, is.change)
	if why.text != "" {
		s.problems[is.change] = why
	}
	s.mu.Unlock()
	close(is.ended)
}

// watch stops a test whose line is gone, because an undo can come from an agent, a terminal or an editor too. Then no page
// has the line, and nobody could stop the runs. A single look can fall into the moment in which an editor saves the file.
func (s *Service) watch(ctx context.Context, is *Working, t *Test) {
	look := time.NewTicker(s.lookEvery)
	defer look.Stop()
	for missed := 0; missed < 2; {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
		text, err := os.ReadFile(t.Change.Edit.File)
		if err == nil && strings.Contains(string(text), t.line()) || err != nil && !errors.Is(err, os.ErrNotExist) {
			missed = 0
			continue
		}
		missed++
	}
	s.note(func() {
		if ctx.Err() == nil {
			is.isGone, is.Phase = true, Stopping
			is.stop()
		}
	})
}

// open makes the test ready. isNew says if it begins anew after one that is over.
func (s *Service) open(ctx context.Context, is *Working, agreed Agreed) (t *Test, isNew bool, err error) {
	place := PlaceOf(s.section.Folder())
	var earlier *Earlier
	err = s.section.View(func(db *coding.DB) error {
		change, err := db.SetupChange(ctx, is.change)
		if err != nil {
			return err
		}
		offer, err := Look(ctx, db, place, change)
		if err != nil {
			return err
		}
		t = Open(place, change, offer)
		earlier, err = EarlierOf(ctx, place.Data, change)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	// Said at the click, it does not stay on the page after the other one is done.
	if release, err := skilltest.Hold(filepath.Join(t.Folder, lockName)); err == nil {
		_ = release() // Prepare takes it.
	} else if errors.Is(err, skilltest.ErrBusy) {
		return nil, false, err
	}
	requests := t.Requests
	if earlier.Paused != nil {
		requests, t.Model = earlier.Paused.Requests, earlier.Paused.Model
	}
	if _, most := verdict.ChangeRuns(len(requests)); most > agreed.MostRuns {
		return nil, false, ErrMoreRuns
	}
	if err := s.use(ctx, t); err != nil {
		return nil, false, err
	}
	t.Say = func(line string) { s.note(func() { is.Says = line }) }
	t.Note = func(done, of int) { s.note(func() { is.Done, is.Of = done, of }) }
	s.note(func() { is.Requests, is.Model, is.Unseen = requests, t.Model, t.Unseen })
	return t, agreed.Again || earlier.Again && !hasResult(earlier), nil
}

// hasResult is true when the last start is finished.
func hasResult(e *Earlier) bool { return e.Last != nil && e.Why == "" }

func (s *Service) note(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// goTo sets the phase, unless the person stopped the test.
func (s *Service) goTo(ctx context.Context, is *Working, phase Phase) {
	s.note(func() {
		if ctx.Err() == nil {
			is.Phase = phase
		}
	})
}

// run does the test and says why it came to no result, or "" when the files say it or the person stopped it.
func (s *Service) run(ctx context.Context, is *Working, t *Test, isNew bool) (why string) {
	defer func() {
		if err := t.Close(); err != nil {
			slog.Warn("coding_change_test_copies_stay", "err", err)
		}
	}()
	err := s.play(ctx, is, t, isNew)
	if err == nil {
		return ""
	}
	if ctx.Err() != nil {
		s.note(func() {
			if is.isGone {
				why = "The test stopped, because the line is not in " + t.Change.Edit.File + " any more. The runs that are done are kept."
			}
		})
		return why
	}
	if errors.Is(err, ErrNoTest) || errors.Is(err, skilltest.ErrOver) {
		if earlier, err := EarlierOf(ctx, t.Data, t.Change); err == nil && earlier.Why != "" {
			return ""
		}
	}
	return problemOf(err)
}

func (s *Service) play(ctx context.Context, is *Working, t *Test, isNew bool) error {
	last, err := t.Prepare(ctx, isNew)
	if err != nil || last != nil {
		return err
	}
	s.note(func() { is.Requests, is.Unseen, is.Model = t.Requests, t.Unseen, t.Model })
	if is.promised && t.Unseen != "" {
		s.goTo(ctx, is, Asking)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-is.yes:
		}
	}
	done, err := t.done()
	if err != nil {
		return err
	}
	usual, _ := verdict.ChangeRuns(len(t.Requests))
	s.note(func() { is.Done, is.Of = done, max(usual, done) })
	s.goTo(ctx, is, Running)
	_, err = t.Play(ctx)
	return err
}

// problemOf says it for the person.
func problemOf(err error) string {
	text := err.Error()
	switch {
	case errors.Is(err, skilltest.ErrBusy):
		return "This test runs already, in a terminal or in another Crossrig. Its result shows up here."
	case errors.Is(err, skilltest.ErrPaused):
		return "The test waits: " + strings.TrimSuffix(strings.TrimPrefix(text, skilltest.ErrPaused.Error()+": "), ".") + ". The runs that are done are kept."
	case errors.Is(err, ErrNoTest):
		return WhyNot(err)
	}
	slog.Error("coding_change_test_failed", "err", err)
	return "The test stopped: " + strings.TrimSuffix(text, ".") + "."
}

// GoOn is the yes to a test that asks.
func (s *Service) GoOn(change string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working == nil || s.working.change != change || s.working.Phase != Asking {
		return ErrNotWaiting
	}
	s.working.Phase = Running
	s.working.yes <- struct{}{}
	return nil
}

// Stop ends the test of a change when it is going on. Runs that are done are kept.
func (s *Service) Stop(change string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working != nil && s.working.change == change {
		s.working.Phase = Stopping
		s.working.stop()
	}
}

// StopAll ends the test and waits for that, before the data of the person goes.
func (s *Service) StopAll() {
	s.mu.Lock()
	is := s.working
	if is != nil {
		is.Phase = Stopping
		is.stop()
	}
	s.mu.Unlock()
	if is != nil {
		<-is.ended
	}
	s.mu.Lock()
	clear(s.problems) // The next line can get the id of one that was deleted.
	s.mu.Unlock()
}

// Close is StopAll for the end of the server.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.StopAll()
}
