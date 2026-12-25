package changetest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

// TestPlay_Grades has one kind of run each, which all runs of a test then are.
func TestPlay_Grades(t *testing.T) {
	t.Parallel()
	byShell := bash("python3 - <<'EOF'\nopen('cart.go', 'a').write('// new')\nEOF")
	answers := func(output string) func(context.Context, *skilltest.Job, []string) (*skilltest.Attempt, error) {
		return func(ctx context.Context, job *skilltest.Job, lines []string) (*skilltest.Attempt, error) {
			a, err := tryBroken(ctx, job, lines)
			for _, one := range a.Calls {
				if one.Failed {
					one.Output = "Exit code 1\n" + output
				}
			}
			return a, err
		}
	}
	tryNever := func(_ context.Context, _ *skilltest.Job, lines []string) (*skilltest.Attempt, error) {
		return attempt(0, call{tool: "Bash", line: lines[0], output: "Exit code 1\n" + failed, isError: true}), nil
	}
	trySlow := func(ctx context.Context, job *skilltest.Job, lines []string) (*skilltest.Attempt, error) {
		a, err := tryBroken(ctx, job, lines)
		if slices.ContainsFunc(a.Calls, func(one *skilltest.Call) bool { return one.Failed }) {
			a.End = skilltest.EndTime
		}
		return a, err
	}
	for name, tt := range map[string]struct {
		calls  []call
		end    skilltest.End
		try    func(context.Context, *skilltest.Job, []string) (*skilltest.Attempt, error)
		writes string // A file that the run leaves behind.
		lock   int    // How often the lock refused something.
		want   Word
	}{
		"a script changed the file":              {calls: []call{byShell}, writes: "cart.go", try: tryBroken, want: Right},
		"its whole suite fails behind the lock":  {calls: []call{edit, badTest}, writes: "cart.go", try: tryBroken, want: Right},
		"the check of the task fails":            {calls: []call{edit, bash("go test ./...")}, writes: brokenName, try: tryBroken, want: Wrong},
		"the check fails because of the lock":    {calls: []call{edit, badTest}, writes: brokenName, try: answers("listen tcp: bind: operation not permitted"), want: Unclear},
		"what it ran itself does not count":      {calls: []call{edit, bash("go test ./...")}, writes: brokenName, try: answers("listen tcp: bind: operation not permitted"), want: Unclear},
		"the lock refused something it needed":   {calls: []call{edit, badTest}, writes: brokenName, try: tryBroken, lock: 1, want: Unclear},
		"the lock refused what it did not need":  {calls: []call{edit, badTest}, writes: "cart.go", try: tryBroken, lock: 1, want: Right},
		"its check never passed before":          {calls: []call{edit, bash("go test ./...")}, writes: "cart.go", try: tryNever, want: Unclear},
		"its check takes too long after it":      {calls: []call{edit, bash("go test ./...")}, writes: brokenName, try: trySlow, want: Unclear},
		"nobody can check":                       {calls: []call{edit, badTest}, writes: "cart.go", want: Unclear},
		"it changed nothing":                     {calls: []call{bash("go test ./...")}, try: tryBroken, want: Wrong},
		"Git ignores what it changed":            {calls: []call{edit}, try: tryBroken, want: Unclear},
		"it changed nothing, and was refused":    {calls: []call{bash("go test ./...")}, try: tryBroken, lock: 1, want: Unclear},
		"our time was over":                      {calls: []call{edit, badTest}, end: skilltest.EndTime, writes: brokenName, try: tryBroken, want: Unclear},
		"our time was over after a passed check": {calls: []call{edit, bash("go test ./...")}, end: skilltest.EndTime, writes: "cart.go", try: tryBroken, want: Unclear},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, 3, nil)
			test := newTest(t, w, func(_ context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
				if tt.writes != "" {
					assert.NoError(t, os.WriteFile(filepath.Join(job.Lock.Run, tt.writes), []byte("package cart // new\n"), 0o600))
				}
				a := attempt(1, tt.calls...)
				a.Refused = tt.lock
				if tt.end != "" {
					a.End = tt.end
				}
				return a, nil
			})
			test.Try = tt.try
			r := play(t, test)
			require.Len(t, r.Requests, 3)
			for _, one := range r.Requests {
				assert.Equal(t, tt.want, one.Without.Word)
				assert.Equal(t, tt.want, one.With.Word)
			}
		})
	}
}

// TestPlay_OneSlip has the problem once in each run with the line, and each time without it.
func TestPlay_OneSlip(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 4, nil)
	r := play(t, newTest(t, w, func(_ context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
		if job.Expect.With {
			return works(job, attempt(1, edit, bash(piped), bash("go test ./..."), bash("go test ./...")))
		}
		return works(job, attempt(1, edit, bash(piped), bash(piped), bash("go test ./...")))
	}))
	assert.Equal(t, verdict.Fewer, r.Verdict.Problem)
	assert.Contains(t, r.Says()[0], "Counted by check, that is 8 of 12 without the line, and 4 of 12 with it.")
}

// TestGrade_Again has checks after a run that do not say the same each time, or show a key.
func TestGrade_Again(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 3, nil)
	w.Write(t, "tax/tax.go", "package tax\n")
	w.Commit(t, 0, "Work")
	w.Write(t, "tax/tax.go", "package tax\n\n// Rate is new.\nconst Rate = 1\n")
	w.Commit(t, 0, "Add the rate of the tax")
	test := newTest(t, w, careful)
	_, err := test.Prepare(t.Context(), false)
	require.NoError(t, err)
	defer func() { require.NoError(t, test.Close()) }()
	at := slices.IndexFunc(test.Requests, func(r Request) bool { return r.Change != "" })
	require.GreaterOrEqual(t, at, 0)
	request := &test.Requests[at]
	assert.True(t, request.Passed)
	assert.Equal(t, request.files, skilltest.ChangeFiles(t.Context(), w.Project, request.Change), "goOn gets them again")
	grade := func(answers ...*skilltest.Attempt) (r skilltest.Result, times int) {
		job, done, err := test.job(t.Context(), request, true)
		defer done()
		require.NoError(t, err)
		test.Try = func(_ context.Context, _ *skilltest.Job, lines []string) (*skilltest.Attempt, error) {
			assert.Equal(t, []string{"go test ./tax"}, lines)
			times++
			return answers[times-1], nil
		}
		require.NoError(t, test.grade(t.Context(), &r, true, attempt(0), request, job))
		return r, times
	}
	bad, good, leaks := attempt(0, badTest), attempt(0, bash("go test ./tax")), attempt(0)
	leaks.Broken = skilltest.SawSecret
	r, times := grade(bad, good)
	assert.Equal(t, 2, times)
	assert.True(t, r.Passed, "a failure by chance")
	r, _ = grade(bad, bad)
	assert.Equal(t, skilltest.Result{}, r, "wrong")
	r, _ = grade(leaks)
	assert.Equal(t, skilltest.SawSecret, r.Broken)
}

// TestPrepare_NoJudge has checks that nobody can run, so no run could be right.
func TestPrepare_NoJudge(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 3, nil)
	no := func(context.Context, *skilltest.Job, []string) (*skilltest.Attempt, error) {
		return nil, fmt.Errorf("%w: another server", skilltest.ErrNotTried)
	}
	test := newTest(t, w, careful)
	test.Try = no
	_, err := test.Prepare(t.Context(), false)
	require.NoError(t, err)
	assert.Equal(t, "The check of only 0 of 3 tasks can run in a closed copy, so these runs can't say if earlier work still succeeds with the line. They only say if the problem came up less often.", test.Unseen)
	require.NoError(t, test.Close())
	test = newTest(t, w, careful)
	test.Try, test.Faults = no, nil
	_, err = test.Prepare(t.Context(), false)
	require.ErrorIs(t, err, ErrNoTest)
	require.ErrorContains(t, err, "will most likely not show the problem either")
	require.NoError(t, test.Close())
}
