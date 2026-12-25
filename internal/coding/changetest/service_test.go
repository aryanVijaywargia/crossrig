package changetest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/madeup"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
)

// newService has the tests of a server on a made-up project. use gives each test its agent.
func newService(t *testing.T, w *madeup.World, use func(*Test)) *Service {
	t.Helper()
	w.Close(t)
	t.Setenv("HOME", w.Home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	section := coding.NewService(filepath.Join(w.Data, "coding.db"))
	section.Start(t.Context())
	s := NewService(section, func(_ context.Context, test *Test) error {
		use(test)
		return nil
	})
	t.Cleanup(func() {
		s.Close()
		assert.NoError(t, section.Close())
	})
	return s
}

func agreedTo(runs int) Agreed { return Agreed{MostRuns: runs, ShowsProblem: true} }

// ended waits until no test of the change is going on, and returns why there is no result.
func ended(t *testing.T, s *Service, change string) (problem string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var working *Working
		working, problem = s.Now(change)
		return working == nil
	}, 5*time.Minute, 10*time.Millisecond) // The real Claude Code needs more than one.
	return problem
}

func inPhase(t *testing.T, s *Service, change string, phase Phase) *Working {
	t.Helper()
	var is *Working
	require.Eventually(t, func() bool {
		is, _ = s.Now(change)
		return is != nil && is.Phase == phase
	}, time.Minute, 5*time.Millisecond, phase)
	return is
}

func TestService(t *testing.T) {
	w := newWorld(t, 4, nil)
	id, open := w.Change.ID(), make(chan struct{})
	s := newService(t, w, func(test *Test) {
		test.AtOnce = 1
		test.Do = func(ctx context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
			select {
			case <-open:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return careful(ctx, job)
		}
	})
	earlier := func() *Earlier {
		t.Helper()
		e, err := EarlierOf(t.Context(), w.Data, w.Change)
		require.NoError(t, err)
		return e
	}

	require.ErrorIs(t, s.Start(t.Context(), id, agreedTo(8)), ErrMoreRuns, "the person agreed to 8, and it can take 24")
	require.ErrorIs(t, s.Start(t.Context(), "change_99", agreedTo(24)), coding.ErrNotFound)
	is, _ := s.Now(id)
	assert.Nil(t, is)

	// A stop after some runs keeps them.
	request, done := context.WithCancel(t.Context())
	require.NoError(t, s.Start(request, id, agreedTo(24)))
	done() // The request of the page ends, and the test goes on.
	is = inPhase(t, s, id, Running)
	assert.Equal(t, []any{0, 8, 4}, []any{is.Done, is.Of, len(is.Requests)})
	require.ErrorIs(t, s.Start(t.Context(), id, agreedTo(24)), ErrOneRuns)
	require.ErrorIs(t, s.GoOn(id), ErrNotWaiting)
	for range 3 {
		open <- struct{}{}
	}
	require.Eventually(t, func() bool { is, _ := s.Now(id); return is.Done == 3 }, time.Minute, 5*time.Millisecond)
	s.Stop("change_99")
	s.Stop(id)
	assert.Empty(t, ended(t, s, id), "the person knows why it stopped")
	e := earlier()
	require.NotNil(t, e.Paused)
	assert.Equal(t, []any{3, "claude-opus-5-6", 4}, []any{e.Paused.Done, e.Paused.Model, len(e.Paused.Requests)})
	assert.Equal(t, Command(w.Change), e.Command(w.Change), "it goes on, and is no new one")

	// It goes on with those that are missing.
	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	assert.Equal(t, 3, inPhase(t, s, id, Running).Done)
	close(open)
	assert.Empty(t, ended(t, s, id))
	e = earlier()
	require.NotNil(t, e.Last)
	assert.Equal(t, 8, e.Last.Runs)
	assert.Nil(t, e.Paused)
	assert.Equal(t, Command(w.Change)+" --again", e.Command(w.Change))

	// Without again, a result that the person has not seen is not thrown away, and nothing runs.
	first := e.Last.FinishedAt
	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	assert.Empty(t, ended(t, s, id))
	assert.Equal(t, first, earlier().Last.FinishedAt)
	require.NoError(t, s.Start(t.Context(), id, Agreed{MostRuns: 24, ShowsProblem: true, Again: true}))
	assert.Empty(t, ended(t, s, id))
	assert.True(t, earlier().Last.FinishedAt.After(first))
	assert.NoDirExists(t, (&Place{Home: w.Home, Data: w.Data}).runs(w.Change), "no copy stays")
}

// TestService_Problems says why a start came to no result.
func TestService_Problems(t *testing.T) {
	w := newWorld(t, 4, nil)
	id := w.Change.ID()
	var do Agent
	var works error
	s := newService(t, w, func(test *Test) {
		test.Do = do
		test.Works = func(context.Context, *skilltest.Job) error { return works }
		test.Try = (&checks{}).try
	})
	start := func() string {
		t.Helper()
		require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
		return ended(t, s, id)
	}

	works = fmt.Errorf("%w: %w: no sandbox here", skilltest.ErrNotTried, skilltest.ErrNoStart)
	assert.Contains(t, start(), "Claude Code does not work in a closed folder, so no run could: no sandbox here. No run was started.")
	works = nil

	release, err := skilltest.Hold(filepath.Join(folderOf(w.Data, w.Change), lockName))
	require.NoError(t, err)
	require.ErrorIs(t, s.Start(t.Context(), id, agreedTo(24)), skilltest.ErrBusy)
	_, why := s.Now(id)
	assert.Empty(t, why, "it is not true any more when the other one is done")
	require.NoError(t, release())

	do = func(ctx context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
		a, err := careful(ctx, job)
		a.Limit = "the five hour limit is nearly used up"
		return a, err
	}
	assert.Equal(t, "The test waits: the five hour limit is nearly used up. The runs that are done are kept.", start())

	log := filepath.Join(folderOf(w.Data, w.Change), "1", logName)
	later := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(log, later, later))
	_, why = s.Now(id)
	assert.Empty(t, why, "a terminal went on with it")
	require.NoError(t, os.Chtimes(log, time.Time{}, time.Now()))

	assert.NotEmpty(t, start())
	s.StopAll()
	_, why = s.Now(id)
	assert.Empty(t, why, "another line can get this id after Delete everything")

	do = careful
	assert.Empty(t, start(), "it goes on, and the old problem is gone")

	// The end of the server ends the test, and nothing starts after it.
	do = func(ctx context.Context, _ *skilltest.Job) (*skilltest.Attempt, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	require.NoError(t, s.Start(t.Context(), id, Agreed{MostRuns: 24, ShowsProblem: true, Again: true}))
	inPhase(t, s, id, Running)
	s.Close()
	is, _ := s.Now(id)
	assert.Nil(t, is)
	require.ErrorIs(t, s.Start(t.Context(), id, Agreed{MostRuns: 24, ShowsProblem: true, Again: true}), context.Canceled)
}

// TestService_Asks has requests that can show the problem, and whose checks can't pass in a copy. The commits in their
// place can't promise it, so the person has to say yes once more.
func TestService_Asks(t *testing.T) {
	w := newWorld(t, 4, nil)
	for i := range 4 {
		name := fmt.Sprintf("good%d", i)
		w.Write(t, name+"/a.go", "package a\n")
		w.Commit(t, 0, "Work")
		w.Write(t, name+"/a.go", "package a\n\n// A is new.\nconst A = 1\n")
		w.Commit(t, 0, "Add the number of "+name)
	}
	id, runs := w.Change.ID(), make(chan struct{}, 100)
	s := newService(t, w, func(test *Test) {
		test.past.Sessions, test.past.Showed = 10, 1 // Rare, but it came up in each of these requests.
		test.Do = func(ctx context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
			runs <- struct{}{}
			return careful(ctx, job)
		}
		test.Try = func(_ context.Context, job *skilltest.Job, lines []string) (*skilltest.Attempt, error) {
			if _, err := os.Stat(filepath.Join(job.Lock.Run, "good0")); err != nil { // A request, which is older.
				return &skilltest.Attempt{End: skilltest.EndTime}, nil
			}
			return attempt(1, bash(lines[0])), nil
		}
	})
	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	is := inPhase(t, s, id, Asking)
	assert.Contains(t, is.Unseen, "only 1 of 10 earlier sessions")
	assert.Empty(t, runs, "no run without the yes")
	s.Stop(id)
	assert.Empty(t, ended(t, s, id))
	assert.Empty(t, runs)

	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	inPhase(t, s, id, Asking)
	require.NoError(t, s.GoOn(id))
	assert.Empty(t, ended(t, s, id))
	assert.Len(t, runs, 8)

	// The page said it before the click.
	require.NoError(t, s.Start(t.Context(), id, Agreed{MostRuns: 24, Again: true}))
	assert.Empty(t, ended(t, s, id))
	assert.Len(t, runs, 16)
}

// TestService_LineGone has a line that an agent or an editor takes out while its test runs.
func TestService_LineGone(t *testing.T) {
	w := newWorld(t, 4, nil)
	id := w.Change.ID()
	s := newService(t, w, func(test *Test) {
		test.Do = func(ctx context.Context, _ *skilltest.Job) (*skilltest.Attempt, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
	})
	s.lookEvery = 10 * time.Millisecond
	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	inPhase(t, s, id, Running)
	time.Sleep(10 * s.lookEvery)
	is, _ := s.Now(id)
	require.NotNil(t, is, "the line is there")
	require.NoError(t, os.WriteFile(w.Change.Edit.File, []byte("- "+w.Change.Name+" Always.\n"), 0o600))
	assert.Contains(t, ended(t, s, id), "The last test stopped, because the line was not in "+w.Change.Edit.File)
}

// TestEarlierOf_TriedAll has a start that found too few tasks and knows no other ones: the next one has to try them anew.
func TestEarlierOf_TriedAll(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 4, nil)
	test := newTest(t, w, careful)
	test.Try = func(context.Context, *skilltest.Job, []string) (*skilltest.Attempt, error) {
		return &skilltest.Attempt{End: skilltest.EndTime}, nil
	}
	_, err := test.Prepare(t.Context(), false)
	require.ErrorIs(t, err, ErrNoTest)
	require.NoError(t, test.Close())
	e, err := EarlierOf(t.Context(), w.Data, w.Change)
	require.NoError(t, err)
	assert.True(t, e.Again)
	assert.Contains(t, e.Why, "The next start tries all of them once more.")

	require.NoError(t, os.Remove(filepath.Join(test.Folder, startName)))
	require.NoError(t, os.MkdirAll(filepath.Join(test.Folder, "1"), 0o700))
	require.NoError(t, end(filepath.Join(test.Folder, "1"), "its copies of the project are gone"))
	e, err = EarlierOf(t.Context(), w.Data, w.Change)
	require.NoError(t, err)
	assert.Equal(t, &Earlier{Why: "The last test can't go on: its copies of the project are gone.", Again: true}, e)
	assert.Equal(t, "The test stopped: the disk is full.", problemOf(errors.New("the disk is full")))
}

// TestService_NoJudge has checks that nobody can run, after a start that came to nothing for another reason.
func TestService_NoJudge(t *testing.T) {
	w := newWorld(t, 3, nil)
	id := w.Change.ID()
	folder := filepath.Join(folderOf(w.Data, w.Change), "1")
	require.NoError(t, os.MkdirAll(folder, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, overName), []byte("an old reason"), 0o600))
	s := newService(t, w, func(test *Test) {
		test.Do, test.Faults = careful, nil
		test.Try = func(context.Context, *skilltest.Job, []string) (*skilltest.Attempt, error) {
			return nil, fmt.Errorf("%w: another server", skilltest.ErrNotTried)
		}
	})
	require.NoError(t, s.Start(t.Context(), id, agreedTo(24)))
	assert.Equal(t, "The check of only 0 of 3 tasks can run in a closed copy, so these runs can't say if earlier work still succeeds with the line, and they will most likely not show the problem either (another server).", ended(t, s, id))
}
