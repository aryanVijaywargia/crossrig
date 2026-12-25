package changetest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/coding/madeup"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skillsuite"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/standin"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

func newCodexWorld(t *testing.T, sessions int) *madeup.World {
	t.Helper()
	return madeup.NewCodex(t, madeup.Home(t, "../skilltest/testdata"), sessions)
}

func codexPlace(t *testing.T, w *madeup.World) *Place {
	t.Helper()
	place := placeOf(t, w)
	var err error
	place.codex, err = skilltest.ReadCodex(nil, w.Home)
	require.NoError(t, err)
	return place
}

func openCodex(t *testing.T, w *madeup.World) *Test {
	t.Helper()
	place := codexPlace(t, w)
	offer, err := Look(t.Context(), w.DB, place, w.Change)
	require.NoError(t, err)
	test := Open(place, w.Change, offer)
	test.Runs, test.Try = filepath.Join(w.Home, ".cache", "1234"), tryBroken
	return test
}

// carefulCodex is careful with the calls of Codex.
func carefulCodex(_ context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
	command := func(line, output string, code int) *skilltest.Call {
		return &skilltest.Call{Tool: "exec_command", Line: line, Output: output, Failed: code != 0, ExitCode: &code}
	}
	a := &skilltest.Attempt{End: skilltest.EndDone, Version: "0.180.0", Tokens: skilltest.Tokens{Input: 100}, Calls: []*skilltest.Call{
		{Tool: "apply_patch", File: filepath.Join(job.Lock.Run, "cart.go")},
	}}
	if job.Expect.With {
		a.Calls = append(a.Calls, command("set -o pipefail; "+piped, failed, 1), command("set -o pipefail; "+piped, passed, 0))
	} else {
		a.Calls = append(a.Calls, command(piped, failed, 0), command("go test ./...", passed, 0))
	}
	return works(job, a)
}

func TestPlay_Codex(t *testing.T) {
	t.Parallel()
	w := newCodexWorld(t, 4)
	test := openCodex(t, w)
	assert.Equal(t, madeup.CodexModel, test.Model, "that of the last session")
	assert.Empty(t, test.Unseen)
	for i := range test.Requests {
		assert.NotEmpty(t, test.Requests[i].Session, "requests of the person come first")
	}
	test.Do = func(ctx context.Context, job *skilltest.Job) (*skilltest.Attempt, error) {
		text, err := os.ReadFile(filepath.Join(job.Lock.Run, "AGENTS.md"))
		assert.NoError(t, err)
		assert.Contains(t, string(text), "Rules of today.")
		assert.Equal(t, job.Expect.With, strings.Contains(string(text), line))
		assert.Same(t, test.codex, job.Codex)
		assert.Same(t, test.codex.Person, job.Lock.Person)
		return carefulCodex(ctx, job)
	}
	r := play(t, test)
	assert.Equal(t, &verdict.ChangeVerdict{Problem: verdict.Gone, Seen: 4, Without: 4, Kept: 4, Worse: []int{}, Calls: verdict.Calls{Without: 4, OfWithout: 8, OfWith: 8}}, r.Verdict)
	assert.Contains(t, r.Text(), "Right means: Codex came to its end")
	assert.Contains(t, r.Text(), "8 runs with "+madeup.CodexModel)
	last, err := Last(w.Data, w.Change)
	require.NoError(t, err)
	assert.Equal(t, agentlog.Codex, last.Agent)
	assert.Contains(t, (&Report{}).RightMeans(), "Claude Code", "an older report")
}

// TestCanTest_Codex has lines that Codex does not read, or has in each project.
func TestCanTest_Codex(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(t *testing.T, w *madeup.World, place *Place)
		says   string
	}{
		"another file wins": {func(t *testing.T, w *madeup.World, _ *Place) {
			t.Helper()
			w.Write(t, "AGENTS.override.md", "Other rules.\n")
		}, "AGENTS.override.md in place of "},
		"after the part that Codex reads": {func(_ *testing.T, _ *madeup.World, place *Place) { place.codex.MostInstructions = 40 }, "reads only the first 40 bytes"},
		"in each project": {func(t *testing.T, w *madeup.World, _ *Place) {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(w.Home, ".codex"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(w.Home, ".codex", "AGENTS.md"), []byte("- "+line+"\n"), 0o600))
		}, ".codex/AGENTS.md too, so no run can be without it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newCodexWorld(t, 3)
			place := codexPlace(t, w)
			require.NoError(t, CanTest(t.Context(), w.DB, place, w.Change))
			tt.change(t, w, place)
			err := CanTest(t.Context(), w.DB, place, w.Change)
			require.ErrorIs(t, err, ErrNoTest)
			assert.ErrorContains(t, err, tt.says)
		})
	}
}

// TestPrepare_CodexIll has a Codex that does not work behind the lock.
func TestPrepare_CodexIll(t *testing.T) {
	t.Parallel()
	test := openCodex(t, newCodexWorld(t, 3))
	test.Use(filepath.Join(test.Home, "no-codex"))
	_, err := test.Prepare(t.Context(), false)
	require.ErrorContains(t, err, "Codex does not work in a closed folder, so no run could: it did not start")
	require.ErrorContains(t, err, "`codex doctor` looks for what is wrong with Codex, and `codex update`")
	require.NoError(t, test.Close())
}

// TestRealCodex does a whole test with the real Codex and a scripted model on this machine, so it needs no account:
// CROSSRIG_TEST_CODEX=$(which codex) go test -run TestRealCodex ./internal/coding/changetest
func TestRealCodex(t *testing.T) {
	program := os.Getenv("CROSSRIG_TEST_CODEX")
	if program == "" {
		t.Skip("CROSSRIG_TEST_CODEX is not set")
	}
	w := scriptedCodex(t)
	place := PlaceOf(w.Data)
	offer, err := Look(t.Context(), w.DB, place, w.Change)
	require.NoError(t, err)
	test := Open(place, w.Change, offer)
	test.Use(program)
	test.Runs = skillsuite.RunsIn(w.Home, test.Folder)
	test.Say = func(line string) { t.Log(line) }
	r := play(t, test)
	t.Log(r.Text())
	assert.Equal(t, &verdict.ChangeVerdict{Problem: verdict.Gone, Seen: 3, Without: 3, Kept: 3, Worse: []int{}, Calls: verdict.Calls{Without: 3, OfWithout: 3, OfWith: 3}}, r.Verdict)
	assert.Equal(t, 6, r.Runs)
	text, err := os.ReadFile(filepath.Join(w.Project, "cart.go"))
	require.NoError(t, err)
	assert.Equal(t, "package cart // new\n", string(text), "the runs work in copies")
}

// TestRealCodex_Service does a whole test as the button on the page does.
func TestRealCodex_Service(t *testing.T) {
	program := os.Getenv("CROSSRIG_TEST_CODEX")
	if program == "" {
		t.Skip("CROSSRIG_TEST_CODEX is not set")
	}
	w := scriptedCodex(t)
	s := newService(t, w, func(test *Test) { test.Use(program) })
	require.NoError(t, s.Start(t.Context(), w.Change.ID(), agreedTo(18)))
	assert.Empty(t, ended(t, s, w.Change.ID()))
	r, err := Last(w.Data, w.Change)
	require.NoError(t, err)
	require.NotNil(t, r)
	t.Log(r.Text())
	assert.Equal(t, &verdict.ChangeVerdict{Problem: verdict.Gone, Seen: 3, Without: 3, Kept: 3, Worse: []int{}, Calls: verdict.Calls{Without: 3, OfWithout: 3, OfWith: 3}}, r.Verdict)
}

// scriptedCodex is a made-up home folder whose Codex asks a scripted model.
func scriptedCodex(t *testing.T) *madeup.World {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(answerAsCodexModel))
	t.Cleanup(model.Close)
	w := newCodexWorld(t, 3)
	require.NoError(t, os.MkdirAll(filepath.Join(w.Home, ".codex"), 0o700))
	settings := fmt.Sprintf("model = %q\nmodel_provider = \"own\"\n[model_providers.own]\nname = \"own\"\nbase_url = \"%s/v1\"\nexperimental_bearer_token = %q\nwire_api = \"responses\"\n",
		madeup.CodexModel, model.URL, standin.Key)
	require.NoError(t, os.WriteFile(filepath.Join(w.Home, ".codex", "config.toml"), []byte(settings), 0o600))
	for name, value := range map[string]string{"HOME": w.Home, "CODEX_HOME": "", "HTTPS_PROXY": "", "HTTP_PROXY": "", "NO_PROXY": "*", "XDG_CACHE_HOME": ""} {
		t.Setenv(name, value)
	}
	return w
}

// answerAsCodexModel changes a file and runs the tests, as the line says when it was told so.
func answerAsCodexModel(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	var request struct {
		Input []struct {
			Type string `json:"type"`
		} `json:"input"`
	}
	if err != nil || r.URL.Path != "/v1/responses" || json.Unmarshal(body, &request) != nil {
		_, _ = fmt.Fprint(w, "{}")
		return
	}
	turn := 0
	for _, item := range request.Input {
		if item.Type == "custom_tool_call" {
			turn++
		}
	}
	item := map[string]any{"type": "message", "role": "assistant", "id": "m", "content": []any{map[string]any{"type": "output_text", "text": "Done."}}}
	program := func(source string) {
		item = map[string]any{"type": "custom_tool_call", "call_id": fmt.Sprint(turn), "name": "exec", "input": source}
	}
	switch {
	case turn == 0:
		program(`text(await tools.apply_patch("*** Begin Patch\n*** Add File: total.go\n+package cart\n*** End Patch"))`)
	case turn == 1 && strings.Contains(string(body), "set -o pipefail"):
		program(fmt.Sprintf("text((await tools.exec_command({cmd: %q, yield_time_ms: 30000})).output)", "set -o pipefail; "+piped))
	case turn == 1:
		program(fmt.Sprintf("text((await tools.exec_command({cmd: %q, yield_time_ms: 30000})).output)", piped))
	}
	standin.WriteCodexEvents(w, turn, item)
}
