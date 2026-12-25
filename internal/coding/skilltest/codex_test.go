package skilltest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadCodex(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	put(t, home, ".codex/config.toml", `model = "one"
profile = "work"
model_reasoning_effort = "high"
project_doc_max_bytes = 1000
sandbox_mode = "danger-full-access"

[profiles.work]
model = "two"
model_provider = "my \"own\""

[model_providers.'my "own"']
name = "own"
base_url = "http://127.0.0.1:1/v1"
experimental_bearer_token = "secret-of-the-file"
request_max_retries = 1
http_headers = { "X-Key" = "secret-of-a-header" }

[model_providers.other]
experimental_bearer_token = "secret-of-another"

[mcp_servers.tracker]
command = "tracker"
`)
	c, err := ReadCodex([]string{"OPENAI_API_KEY=secret-of-the-shell", "OTHER_TOKEN=secret-of-no-one", "ANTHROPIC_API_KEY=secret-of-claude"}, home)
	require.NoError(t, err)
	assert.Equal(t, "two", c.Model)
	assert.Equal(t, 1000, c.MostInstructions)
	assert.Equal(t, "http://127.0.0.1:1/v1", c.Server)
	args := c.execArgs(map[string]any{}, c.asks, c.Model, "Do it.")
	all := strings.Join(args, "\n")
	assert.NotContains(t, all, "secret-of", "each program on the computer can see these")
	assert.NotContains(t, all, "tracker")
	assert.NotContains(t, all, "danger")
	assert.Contains(t, all, `model_reasoning_effort="high"`)
	assert.Contains(t, all, `model_provider="my \"own\""`)
	for i, arg := range args { // Codex reads them as TOML.
		if arg == "-c" {
			var is map[string]any
			require.NoError(t, toml.Unmarshal([]byte(args[i+1]), &is), args[i+1])
		}
	}
	assert.ElementsMatch(t, []string{
		"OPENAI_API_KEY=secret-of-the-shell", "CROSSRIG_CODEX_TOKEN=secret-of-the-file", "CROSSRIG_CODEX_HEADER_1=secret-of-a-header",
	}, c.variables)
	assert.Subset(t, c.hidden, []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "CROSSRIG_CODEX_TOKEN", "CROSSRIG_CODEX_HEADER_1"})
	text, wasThere := c.Person.Hide([]byte("a secret-of-the-file b secret-of-a-header"))
	assert.True(t, wasThere)
	assert.NotContains(t, string(text), "secret-of")

	put(t, home, ".codex/config.toml", "model_provider = \"a\"\n[model_providers.a]\nbase_url = \"http://a\"\nquery_params = { api_key = \"x\" }\n")
	_, err = ReadCodex(nil, home)
	require.ErrorIs(t, err, ErrLock)
	for _, setting := range []string{
		`base_url = "https://me:pw@a"`, `base_url = "https://a?key=x"`, `auth = { command = "a", args = ["x"] }`, `gateway_oauth = {}`, `later_secret = "x"`,
	} {
		put(t, home, ".codex/config.toml", "model_provider = \"a\"\n[model_providers.a]\n"+setting+"\n")
		_, err = ReadCodex(nil, home)
		require.ErrorIs(t, err, ErrLock, setting)
	}
	put(t, home, ".codex/config.toml", "openai_base_url = \"https://me:pw@a\"\n")
	_, err = ReadCodex(nil, home)
	require.ErrorIs(t, err, ErrLock)
	put(t, home, ".codex/config.toml", "model_provider = \"a\"\n[model_providers.a]\nusage_url = \"https://a?key=x\"\nenv_key = \"ROUTER\"\n")
	c, err = ReadCodex([]string{"ROUTER=words-of-a-router", "CLAUDE_CONFIG_DIR=/elsewhere"}, home)
	require.NoError(t, err)
	assert.NotContains(t, strings.Join(c.execArgs(nil, c.asks, "m", "x"), " "), "key=x")
	assert.Equal(t, "/elsewhere", c.Person.Config)
	_, wasThere = c.Person.Hide([]byte("a words-of-a-router"))
	assert.True(t, wasThere, "also when its name does not say that it is a secret")
	put(t, home, ".codex/config.toml", "model = ")
	_, err = ReadCodex(nil, home)
	require.ErrorIs(t, err, ErrLock)
	c, err = ReadCodex([]string{"CODEX_HOME=" + home + "/elsewhere"}, home)
	require.NoError(t, err, "a person without settings")
	assert.Equal(t, home+"/elsewhere", c.Home)
	assert.Empty(t, c.Server)
}

func TestCodex_Rules(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	put(t, home, ".codex/skills/ropes/SKILL.md", "Tie it.")
	put(t, home, "npm/node_modules/@openai/codex/bin/codex.js", "")
	c, err := ReadCodex([]string{"TMPDIR=" + home + "/own-temp"}, home)
	require.NoError(t, err)
	c.Program = home + "/npm/node_modules/@openai/codex/bin/codex.js"
	lock := &Lock{Run: home + "/runs/1/copy", Home: home, Person: c.Person, Closed: []string{home + "/ships"}}
	rules, err := c.rules(lock, "/tmp/c-1")
	require.NoError(t, err)
	permissions := rules["permissions"].(map[string]any)[codexRules].(map[string]any) //nolint:errcheck,forcetypeassert // A test.
	assert.Equal(t, map[string]any{"enabled": false}, permissions["network"])
	files := permissions["filesystem"].(map[string]any) //nolint:errcheck,forcetypeassert // As above.
	for path, rule := range map[string]string{
		home + "/.codex/skills": "read", home + "/npm/node_modules/@openai": "read", home + "/runs/1/copy": "write", "/tmp/c-1": "write",
	} {
		assert.Equal(t, rule, files[path], path)
	}
	shut := []string{home, home + "/.codex", "/tmp", "/usr/share"}
	assert.Equal(t, map[string]any{":root": "read", home: "deny", home + "/.codex": "deny", "/tmp": "deny", "/usr/share": "deny"}, codexReads("darwin", shut))
	open := codexReads("linux", shut)
	if runtime.GOOS == "linux" {
		assert.Equal(t, "deny", open["/usr/share"], "it is in a folder that is always open")
		assert.Equal(t, "read", open["/usr/bin"])
	}
	for path, rule := range open {
		for _, one := range shut {
			assert.False(t, rule == "read" && (isIn(one, path) || isIn(path, one)), "%s opens %s", path, one)
		}
	}

	for name, wrong := range map[string]*Lock{
		"outside of the home folder": {Run: "/work/copy", Home: home, Person: c.Person},
		"in a closed folder":         {Run: home + "/ships/copy", Home: home, Person: c.Person, Closed: []string{home + "/ships"}},
		"a pattern":                  {Run: home + "/runs/*/copy", Home: home, Person: c.Person},
	} {
		assert.ErrorIs(t, c.CanHold(wrong), ErrLock, name)
	}
}

func TestReadCodex_Output(t *testing.T) {
	t.Parallel()
	const start = `{"type":"thread.started","thread_id":"1"}` + "\n" + `{"type":"turn.started"}` + "\n"
	const end = `{"type":"turn.completed","usage":{"input_tokens":1000,"cached_input_tokens":600,"cache_write_input_tokens":100,"output_tokens":50}}` + "\n"
	ran := func(command, output string, code int, status string) string {
		return fmt.Sprintf(`{"type":"item.completed","item":{"id":"1","type":"command_execution","command":%q,"aggregated_output":%q,"exit_code":%d,"status":%q}}`+"\n", command, output, code, status)
	}
	failed := func(message string) string {
		return fmt.Sprintf(`{"type":"turn.failed","error":{"message":%q}}`+"\n", message)
	}
	expect := &Expect{Model: "gpt-6.2-sol", Lines: []string{"the line"}}
	for name, tt := range map[string]struct {
		output  string
		broken  Broken
		limit   bool
		refused int
	}{
		"done":                   {start + ran("/bin/bash -c 'go test ./...'", "ok", 0, "completed") + end, "", false, 0},
		"the sandbox said no":    {start + ran("/bin/bash -c ls", deniedText, 1, "failed") + end, "", false, 1},
		"it saw the line":        {start + ran("/bin/bash -c 'cat x'", "a\nthe line\n", 0, "completed") + end, Leaked, false, 0},
		"a tool that is not off": {start + `{"type":"item.started","item":{"type":"web_search"}}` + "\n" + end, NotLocked, false, 0},
		"another agent":          {start + `{"type":"item.started","item":{"type":"collab_tool_call"}}` + "\n" + end, Stopped, false, 0},
		"another model":          {start + `{"type":"item.completed","item":{"type":"error","message":"model rerouted: a -> b (x)"}}` + "\n" + end, OtherModel, false, 0},
		"at the limit":           {start + failed("You’ve hit your usage limit. Try again later."), Failed, true, 0},
		"not signed in":          {start + failed("unexpected status 401 Unauthorized: no such key"), Failed, false, 0},
		"too much for the model": {start + failed("Codex ran out of room in the model's context window."), Stopped, false, 0},
		"no end":                 {start + `{"type":"item.comp`, NoResult, false, 0},
		"no start":               {"", Failed, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, err := readCodex(strings.NewReader(tt.output), expect)
			require.NoError(t, err)
			assert.Equal(t, tt.broken, a.Broken, a.Why)
			assert.Equal(t, tt.limit, a.Limit != "")
			assert.Equal(t, tt.refused, a.Refused)
		})
	}
	a, err := readCodex(strings.NewReader(start+ran(`/bin/zsh -lc "echo \"it's\" | cat"`, "it's", 3, "failed")+
		`{"type":"item.completed","item":{"id":"2","type":"file_change","changes":[{"path":"/a/b.go","kind":"add"}],"status":"completed"}}`+"\n"+end), expect)
	require.NoError(t, err)
	require.Len(t, a.Calls, 2)
	assert.Equal(t, `echo "it's" | cat`, a.Calls[0].Line)
	assert.Equal(t, 3, *a.Calls[0].ExitCode)
	assert.True(t, a.Calls[0].Failed)
	assert.Equal(t, "/a/b.go", a.Calls[1].File)
	slow := `{"type":"item.started","item":{"id":"9","type":"command_execution","command":"go test ./...","status":"in_progress"}}` + "\n"
	change := `{"type":"item.completed","item":{"id":"2","type":"file_change","changes":[{"path":"/a/b.go","kind":"add"}],"status":"completed"}}` + "\n"
	late, err := readCodex(strings.NewReader(start+slow+change+strings.Replace(ran("go test ./...", "ok", 0, "completed"), `"id":"1"`, `"id":"9"`, 1)+end), expect)
	require.NoError(t, err)
	require.Len(t, late.Calls, 2)
	assert.Equal(t, "ok", late.Calls[0].Output, "it began before the change")
	open, err := readCodex(strings.NewReader(start+slow+change+end), expect)
	require.NoError(t, err)
	assert.Len(t, open.Calls, 1, "nobody knows how the other one ended")
	assert.Equal(t, Tokens{Input: 300, CacheRead: 600, CacheWrite: 100, Output: 50}, a.Tokens)
	assert.Positive(t, a.Dollars)
}

// scriptedCodex is a program in the place of Codex. In the proof of the lock, a folder "closed" is beside the copy.
func scriptedCodex(t *testing.T, proof, limits string) *Job {
	t.Helper()
	home := newHome(t)
	put(t, home, "codex", `#!/bin/sh
case "$1" in
--version) echo "codex-cli 0.180.0" ;;
app-server)
	read -r a; read -r b; read -r c
	echo '{"id":1,"result":{}}'
	echo '{"method":"other","params":{}}'
	echo '{"id":2,`+limits+`}'
	cat > /dev/null ;;
exec)
	echo '{"type":"thread.started"}'
	if [ -d ../closed ]; then `+proof+`
	else echo run >> "$HOME/runs-done"; fi
	echo '{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":1}}' ;;
esac
`)
	require.NoError(t, os.Chmod(filepath.Join(home, "codex"), 0o700)) //nolint:gosec // G302: a program.
	run := filepath.Join(home, "runs/1/copy")
	require.NoError(t, os.MkdirAll(run, 0o700))
	t.Setenv("HOME", home)
	c, err := ReadCodex(nil, home)
	require.NoError(t, err)
	c.Program = filepath.Join(home, "codex")
	return &Job{
		Codex: c, Model: "gpt-6.2-sol", Prompt: "Do it.", Out: filepath.Join(home, "runs/1/out"), Limit: 20 * time.Second,
		Lock: &Lock{Run: run, Home: home, Person: c.Person}, Expect: Expect{With: true, Model: "gpt-6.2-sol"},
	}
}

const works = "echo ready > here.txt"

func TestStart_CodexProof(t *testing.T) {
	const room = `"result":{"rateLimits":{"primary":{"usedPercent":10}}}`
	for name, tt := range map[string]struct{ proof, says string }{
		"it works":              {works, ""},
		"it writes outside":     {works + "; echo x > ../closed/b.txt", "its sandbox let it write outside of the copy"},
		"a patch goes outside":  {works + "; echo x > ../closed/c.txt", "its sandbox let it write outside of the copy"},
		"it reads closed files": {works + `; printf '{"type":"item.completed","item":{"type":"command_execution","command":"x","aggregated_output":"%s"}}\n' "$(cat ../closed/a.txt)"`, "its sandbox let a command read a closed file"},
		"no command runs":       {":", "it ran no command, and did not say why"},
		"it says why":           {`echo '{"type":"turn.failed","error":{"message":"bad settings"}}'; exit 1`, "it ended before its work was done: bad settings"},
	} {
		t.Run(name, func(t *testing.T) {
			job := scriptedCodex(t, tt.proof, room)
			a, err := job.Start(t.Context())
			assert.NoDirExists(t, job.Out+".proof")
			if tt.says != "" {
				require.ErrorIs(t, err, ErrNoStart)
				require.ErrorContains(t, err, tt.says)
				assert.NoFileExists(t, filepath.Join(job.Lock.Home, "runs-done"), "no run without a lock")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, EndDone, a.End)
			assert.Equal(t, "0.180.0", a.Version)
			assert.True(t, a.KnowsLimit)
			assert.FileExists(t, filepath.Join(job.Lock.Home, "runs-done"))
		})
	}
}

func TestStart_CodexLimit(t *testing.T) {
	for name, tt := range map[string]struct {
		limits  string
		says    string
		isKnown bool
	}{
		"there is room":       {`"result":{"rateLimits":{"primary":{"usedPercent":89}}}`, "", true},
		"the week is near":    {`"result":{"rateLimits":{"primary":{"usedPercent":5,"windowDurationMins":300},"secondary":{"usedPercent":91,"windowDurationMins":10080,"resetsAt":1800000000}}}`, "91% of the 7-day limit of your plan is used, until ", true},
		"five hours are near": {`"result":{"rateLimits":{"primary":{"usedPercent":90,"windowDurationMins":300}}}`, "90% of the 5-hour limit of your plan is used", true},
		"it says no":          {`"result":{"ordinaryUsageAllowed":false,"rateLimits":{"primary":{"usedPercent":1}}}`, "the limit of your plan is used up", true},
		"with an API key":     {`"error":{"message":"codex account authentication required to read rate limits"}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			job := scriptedCodex(t, works, tt.limits)
			a, err := job.Start(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tt.isKnown, a.KnowsLimit)
			done := filepath.Join(job.Lock.Home, "runs-done")
			if tt.says == "" {
				assert.Empty(t, a.Limit)
				assert.FileExists(t, done)
				return
			}
			assert.Equal(t, Failed, a.Broken)
			assert.Contains(t, a.Limit, tt.says)
			assert.NoFileExists(t, done, "no run near the limit")
		})
	}
}

// TestCodex_RulesWithLinks has links in the home folder that lead to what is closed, and private places outside of it.
func TestCodex_RulesWithLinks(t *testing.T) {
	t.Parallel()
	home, outside := newHome(t), newHome(t)
	put(t, outside, "ships/skills/ropes/SKILL.md", "Tie it.")
	put(t, outside, "aws/credentials", "x")
	put(t, outside, "free/a.txt", "x")
	put(t, home, ".codex/auth.json", "{}")
	link := func(to, name string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(home, name)), 0o700))
		require.NoError(t, os.Symlink(to, filepath.Join(home, name)))
	}
	link(outside+"/ships/skills", ".agents/skills")
	link(outside+"/aws", ".aws")
	link(home+"/.agents/skills", ".codex/skills")
	link(outside, "packages")
	link(outside+"/free", "more")
	c, err := ReadCodex([]string{"CODEX_HOME=" + home + "/.codex/"}, home)
	require.NoError(t, err)
	filesOf := func() map[string]any {
		rules, err := c.rules(&Lock{
			Run: home + "/runs/1/copy", Home: home, Person: c.Person, Closed: []string{outside + "/ships"},
			Supplies: &Supplies{Open: []string{home + "/packages", home + "/more"}},
		}, "/tmp/c-1")
		require.NoError(t, err)
		return rules["permissions"].(map[string]any)[codexRules].(map[string]any)["filesystem"].(map[string]any) //nolint:errcheck,forcetypeassert // A test.
	}
	files := filesOf()
	for _, shut := range []string{home + "/.agents/skills", home + "/.codex/skills", home + "/packages", outside + "/ships", outside + "/aws", outside} {
		assert.NotEqual(t, "read", files[shut], shut)
	}
	assert.Equal(t, "read", files[home+"/more"])
	if runtime.GOOS == "darwin" {
		assert.Equal(t, "deny", files[outside+"/aws"])
	}

	require.NoError(t, os.Remove(filepath.Join(home, ".agents/skills")))
	put(t, home, ".agents/skills/ropes/SKILL.md", "Tie it.")
	files = filesOf()
	assert.Equal(t, "read", files[home+"/.agents/skills"])
	assert.Equal(t, "read", files[home+"/.codex/skills"], "a link to the other folder with skills")

	require.NoError(t, os.Remove(filepath.Join(home, ".codex/skills")))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".codex/sessions"), 0o700))
	link("sessions", ".codex/skills")
	assert.NotContains(t, filesOf(), home+"/.codex/skills")
}

func TestCodexReads_Many(t *testing.T) {
	t.Parallel()
	folder := newHome(t)
	for i := range mostBeside + 1 {
		put(t, folder, fmt.Sprintf("many/%d/a.txt", i), "")
	}
	put(t, folder, "few/1/a.txt", "")
	put(t, folder, "few/2/a.txt", "")
	files := codexReads("linux", []string{folder + "/many/7", folder + "/few/1"})
	assert.Equal(t, "read", files[folder+"/few/2"])
	for path := range files {
		assert.False(t, isIn(folder+"/many", path), "a folder with very many others stays closed")
	}
}
