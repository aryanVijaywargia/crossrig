package changetest

import (
	"context"
	"errors"
	"log/slog"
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
	stop   context.CancelFunc
	yes    chan struct{}
}

// Service does tests for the pages, one at a time. What a test came to is in the files, as after one in a terminal, so it
// goes on there and the other way round.
type Service struct {
	section *coding.Service
	// use gives a test its agent.
	use func(context.Context, *Test) error

	mu      sync.Mutex
	working *Working
	// problems say why the last start came to no result, by the id of the change, when the files do not say it.
	problems map[string]string
	closed   bool
	ended    sync.WaitGroup
}

// NewService returns the tests for the lines in this section. use gives each test its agent, such as with Test.UseClaude.
func NewService(section *coding.Service, use func(context.Context, *Test) error) *Service {
	return &Service{section: section, use: use, problems: map[string]string{}}
}

// Now returns the test of a change that is going on, or nil, and why the last one ended without a result.
func (s *Service) Now(change string) (working *Working, problem string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working != nil && s.working.change == change {
		is := *s.working
		return &is, ""
	}
	return nil, s.problems[change]
}

// Start does the test of a change in the background, or goes on with it. mostRuns is what the person agreed to. A test
// with a result starts anew only with again, because the person can't have seen the result of one in a terminal.
func (s *Service) Start(ctx context.Context, id string, mostRuns int, again bool) error {
	working, stop := context.WithCancel(context.WithoutCancel(ctx)) // It goes on after the request.
	is := &Working{Phase: Checking, StartedAt: time.Now(), change: id, stop: stop, yes: make(chan struct{}, 1)}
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
	s.ended.Add(1)
	s.mu.Unlock()

	t, isNew, err := s.open(ctx, is, mostRuns, again)
	if err != nil {
		s.end(is, "")
		return err
	}
	go func() { s.end(is, s.run(working, is, t, isNew)) }()
	return nil
}

func (s *Service) end(is *Working, problem string) {
	is.stop()
	s.mu.Lock()
	s.working = nil
	delete(s.problems, is.change)
	if problem != "" {
		s.problems[is.change] = problem
	}
	s.mu.Unlock()
	s.ended.Done()
}

// open makes the test ready. isNew says if it begins anew after one that is over.
func (s *Service) open(ctx context.Context, is *Working, mostRuns int, again bool) (t *Test, isNew bool, err error) {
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
	requests := t.Requests
	if earlier.Paused != nil {
		requests, t.Model = earlier.Paused.Requests, earlier.Paused.Model
	}
	if _, most := verdict.ChangeRuns(len(requests)); most > mostRuns {
		return nil, false, ErrMoreRuns
	}
	if err := s.use(ctx, t); err != nil {
		return nil, false, err
	}
	t.Say = func(line string) { s.note(func() { is.Says = line }) }
	t.Note = func(done, of int) { s.note(func() { is.Done, is.Of = done, of }) }
	s.note(func() { is.Requests, is.Model, is.Unseen = requests, t.Model, t.Unseen })
	return t, again || earlier.Again && !hasResult(earlier), nil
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
func (s *Service) run(ctx context.Context, is *Working, t *Test, isNew bool) (problem string) {
	defer func() {
		if err := t.Close(); err != nil {
			slog.Warn("coding_change_test_copies_stay", "err", err)
		}
	}()
	err := s.play(ctx, is, t, isNew)
	if err == nil || ctx.Err() != nil {
		return ""
	}
	if errors.Is(err, ErrNoTest) || errors.Is(err, skilltest.ErrOver) {
		if earlier, err := EarlierOf(ctx, t.Data, t.Change); err == nil && earlier.Why != "" {
			return ""
		}
	}
	return problemOf(err)
}

func (s *Service) play(ctx context.Context, is *Working, t *Test, isNew bool) error {
	promised := t.Unseen == ""
	last, err := t.Prepare(ctx, isNew)
	if err != nil || last != nil {
		return err
	}
	s.note(func() { is.Requests, is.Unseen, is.Model = t.Requests, t.Unseen, t.Model })
	if promised && t.Unseen != "" { // The person agreed to runs that can show the problem.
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
	if s.working != nil {
		s.working.Phase = Stopping
		s.working.stop()
	}
	s.mu.Unlock()
	s.ended.Wait()
}

// Close is StopAll for the end of the server.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.StopAll()
}
