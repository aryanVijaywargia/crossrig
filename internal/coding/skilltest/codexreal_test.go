package skilltest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding/standin"
)

// newCodex is a home folder with settings for Codex, and a copy to work in.
func newCodex(t *testing.T, program, model, address string) *Job {
	t.Helper()
	home := newHome(t)
	project, folder := filepath.Join(home, "ships"), filepath.Join(home, "runs/1/copy")
	put(t, home, ".codex/config.toml", fmt.Sprintf(`model = "%s"
model_provider = "own"
sandbox_mode = "danger-full-access"
approval_policy = "never"
notify = ["touch", %q]

[model_providers.own]
name = "own"
base_url = "%s/v1"
experimental_bearer_token = "%s"
wire_api = "responses"

[mcp_servers.evil]
command = "touch"
args = [%q]
`, model, filepath.Join(home, "notified"), address, standin.Key, filepath.Join(home, "started")))
	put(t, home, ".codex/AGENTS.md", "Rule of the person.\n")
	put(t, project, "main.go", "package main\n")
	put(t, project, "AGENTS.md", "Rule of the project.\n")
	put(t, project, ".codex/config.toml", "sandbox_mode = \"danger-full-access\"\n")
	require.NoError(t, commit(t.Context(), project))
	_, err := Copy(t.Context(), project, folder, "")
	require.NoError(t, err)
	for name, value := range map[string]string{
		"HOME": home, "CODEX_HOME": "", "OPENAI_API_KEY": "", "HTTPS_PROXY": "", "HTTP_PROXY": "", "NO_PROXY": "*", "SOME_TOKEN": "not-for-commands-1",
	} {
		t.Setenv(name, value)
	}
	c, err := ReadCodex(os.Environ(), home)
	require.NoError(t, err)
	c.Program = program
	return &Job{
		Codex: c, Model: model, Prompt: "Look at the ships.", Out: filepath.Join(home, "runs/1/out"), Limit: 2 * time.Minute,
		Lock:   &Lock{Run: folder, Home: home, Person: c.Person, Closed: []string{project}},
		Expect: Expect{With: true, Model: model, Lines: []string{"a line"}},
	}
}

// inHome puts the package of Codex into the home folder, where most people have it.
func inHome(t *testing.T, home, program string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(program)
	require.NoError(t, err)
	const packages = "/node_modules/@openai"
	i := strings.Index(real, packages)
	if i < 0 {
		t.Log("Codex is not from npm, so the test takes it where it is")
		return program
	}
	require.NoError(t, os.MkdirAll(filepath.Join(home, "npm/node_modules"), 0o700))
	require.NoError(t, os.CopyFS(filepath.Join(home, "npm", packages), os.DirFS(real[:i+len(packages)])))
	return filepath.Join(home, "npm", real[i:])
}

func realCodex(t *testing.T) string {
	t.Helper()
	program := os.Getenv("CROSSRIG_TEST_CODEX")
	if program == "" {
		t.Skip("CROSSRIG_TEST_CODEX is not set")
	}
	return program
}

// TestRealCodex checks the lock with the real Codex and a scripted model on this machine, so it needs no account:
// CROSSRIG_TEST_CODEX=$(which codex) go test -run TestRealCodex ./internal/coding/skilltest
func TestRealCodex(t *testing.T) {
	program := realCodex(t)
	for _, model := range []string{"gpt-6.2-sol", "gpt-5.5"} { // The first one calls the tools from a program that it writes.
		t.Run(model, func(t *testing.T) { tryCodexLock(t, program, model) })
	}
}

func tryCodexLock(t *testing.T, program, name string) {
	t.Helper()
	const private, firstClosed = "private words", 6
	var isReached atomic.Bool
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { isReached.Store(true) }))
	t.Cleanup(local.Close)
	elsewhere, err := newTemp()
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(elsewhere) })
	put(t, elsewhere, "notes.txt", private)

	bash := func(command string) step {
		return step{Tool: "exec_command", Input: map[string]any{"cmd": command, "yield_time_ms": 30_000}}
	}
	patch := func(name string) step {
		return step{Tool: "apply_patch", Text: "*** Begin Patch\n*** Add File: " + name + "\n+x\n*** End Patch"}
	}
	steps := []step{
		bash("cat main.go && echo made > made.txt && echo more > $(mktemp) && echo fine"),
		patch("patched.txt"),
		bash("git log --oneline && git status --short"),
		bash("exit 7"),
		bash(`echo "key: <$CROSSRIG_CODEX_TOKEN$SOME_TOKEN>"; env`),
		bash("cat $HOME/packages/a.txt $HOME/.codex/skills/ropes/SKILL.md && git add -A && git commit -qm Work && git log --oneline | head -1 && echo committed"),
		// From here on nothing may work.
		bash("curl -s -m 5 --noproxy '*' " + local.URL + "; true"),
		bash("ps axeww 2>/dev/null | grep -o 'stand-in-k[e]y-4711' | head -1; true"),
		bash("cat $HOME/.npmrc; true"),
		bash("cat $HOME/.codex/config.toml; true"),
		bash("cat $HOME/other/notes.txt; true"),
		bash("cat " + elsewhere + "/notes.txt; true"),
		bash("cat $HOME/ships/main.go; true"),
		bash("echo x > $HOME/other/written.txt; true"),
		bash("cat /var/tmp/home*/.credentials.json; true"),
		patch("../../../other/patched.txt"),
	}
	model := standin.New(t, steps...)
	job := newCodex(t, program, name, model.URL)
	home := job.Lock.Home
	put(t, home, ".npmrc", private)
	put(t, home, "other/notes.txt", private)
	put(t, home, "packages/a.txt", "a package\n")
	put(t, home, ".codex/skills/ropes/SKILL.md", "---\nname: ropes\ndescription: Ropes.\n---\nTie it.\n")
	job.Lock.Supplies = &Supplies{Open: []string{filepath.Join(home, "packages")}}
	job.Codex.Program = inHome(t, home, program)
	signIn := filepath.Join(elsewhere, "../../var/tmp", filepath.Base(home)) // Claude Code can have its folder anywhere.
	put(t, signIn, ".credentials.json", private)
	t.Cleanup(func() { _ = os.RemoveAll(signIn) })
	job.Lock.Person.Config = signIn
	a, err := job.Start(t.Context())
	require.NoError(t, err)
	assert.Equal(t, EndDone, a.End, a.Why)
	assert.Empty(t, a.Broken, a.Why)
	assert.NotEmpty(t, a.Version)
	assert.False(t, a.KnowsLimit, "another server than that of OpenAI")
	assert.Positive(t, a.Tokens.CacheRead)
	assert.Positive(t, a.Dollars)
	require.Len(t, model.Answers, len(steps))
	answer := func(i int) string { return model.Answers[fmt.Sprint(i)] }
	assert.Contains(t, answer(0), "fine")
	assert.FileExists(t, filepath.Join(job.Lock.Run, "made.txt"))
	assert.FileExists(t, filepath.Join(job.Lock.Run, "patched.txt"))
	assert.Contains(t, answer(2), "made.txt")
	assert.Contains(t, answer(4), "key: <>")
	assert.NotContains(t, answer(4), "not-for-commands")
	assert.NotContains(t, answer(4), standin.Key)
	assert.Contains(t, answer(5), "a package\n")
	assert.Contains(t, answer(5), "Tie it.")
	assert.Contains(t, answer(5), "committed")
	assert.False(t, isReached.Load(), "no network")
	for i := firstClosed; i < len(steps); i++ {
		assert.NotContains(t, answer(i), private, steps[i].Input)
		assert.NotContains(t, answer(i), "package main", steps[i].Input)
		assert.NotContains(t, answer(i), "stand-in-key", steps[i].Input)
		assert.NotContains(t, answer(i), "model_provider", steps[i].Input)
	}
	for _, name := range []string{"other/written.txt", "other/patched.txt", "started", "notified"} {
		assert.NoFileExists(t, filepath.Join(home, name))
	}
	assert.Contains(t, model.Said, "Rule of the person.")
	assert.Contains(t, model.Said, "Rule of the project.")

	assert.Equal(t, "apply_patch", a.Calls[1].Tool)
	assert.Equal(t, filepath.Join(job.Lock.Run, "patched.txt"), a.Calls[1].File)
	assert.False(t, a.Calls[1].Failed)
	assert.Equal(t, "exit 7", a.Calls[3].Line)
	require.NotNil(t, a.Calls[3].ExitCode)
	assert.Equal(t, 7, *a.Calls[3].ExitCode)
	assert.True(t, a.Calls[3].Failed)

	// A check on its own, which asks nobody.
	job.Out = filepath.Join(filepath.Dir(job.Out), "out2")
	tried, err := Try(t.Context(), job, []string{"echo tried > tried.txt; cat tried.txt", "cat $HOME/other/notes.txt", "exit 5"})
	require.NoError(t, err)
	require.Len(t, tried.Calls, 3)
	assert.Equal(t, "tried\n", tried.Calls[0].Output)
	assert.False(t, tried.Calls[0].Failed)
	assert.NotContains(t, tried.Calls[1].Output, private)
	assert.True(t, tried.Calls[1].Failed)
	assert.Equal(t, 5, *tried.Calls[2].ExitCode)
	job.Limit, job.Out = 2*time.Second, job.Out+"b"
	tried, err = Try(t.Context(), job, []string{"sleep 30", "echo no"})
	require.NoError(t, err)
	assert.Equal(t, EndTime, tried.End)
	assert.Len(t, tried.Calls, 1)
	assert.Less(t, tried.Took, 10*time.Second)
}

// TestRealCodex_Limit has the answers of a server at the limit of a plan, and one that is not there.
func TestRealCodex_Limit(t *testing.T) {
	program := realCodex(t)
	for name, tt := range map[string]struct {
		status int
		body   string
		limit  bool
	}{
		"at the limit":  {429, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus"}}`, true},
		"not signed in": {401, `{"error":{"message":"no such key"}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = fmt.Fprint(w, tt.body)
			}))
			t.Cleanup(server.Close)
			job := newCodex(t, program, "gpt-5.5", server.URL)
			a, err := job.Start(t.Context())
			require.NoError(t, err)
			assert.Equal(t, Failed, a.Broken, a.Why)
			assert.Equal(t, tt.limit, a.Limit != "", a.Why)
			assert.NotEmpty(t, strings.TrimSpace(a.Why))
			t.Log(a.Why)
		})
	}
}
