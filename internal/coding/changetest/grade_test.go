package changetest

import (
	"context"
	"os"
	"path/filepath"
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
		"then its own check counts":              {calls: []call{edit, bash("go test ./...")}, writes: brokenName, try: answers("listen tcp: bind: operation not permitted"), want: Right},
		"nobody can check":                       {calls: []call{edit, badTest}, writes: "cart.go", want: Unclear},
		"it changed nothing":                     {calls: []call{bash("go test ./...")}, try: tryBroken, want: Wrong},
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
			return attempt(1, edit, bash(piped), bash("go test ./..."), bash("go test ./...")), nil
		}
		return attempt(1, edit, bash(piped), bash(piped), bash("go test ./...")), nil
	}))
	assert.Equal(t, verdict.Fewer, r.Verdict.Problem)
	assert.Contains(t, r.Says()[0], "Counted by check, that is 8 of 12 without the line, and 4 of 12 with it.")
}
