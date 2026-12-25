package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"

	"github.com/aryanvijaywargia/crossrig/internal/agentsetup"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/changetest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/madeup"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

func TestCodingChangeTest(t *testing.T) {
	w := madeup.New(t, madeup.Home(t, "../coding/skilltest/testdata"), 4, nil)
	w.Close(t)
	t.Setenv("HOME", w.Home)
	server := NewServer(coding.NewService(filepath.Join(w.Data, "coding.db")))
	server.coding.Start(t.Context())
	server.coding.SetPlaces(&agentsetup.Places{ClaudeFolder: filepath.Join(w.Home, ".claude"), ClaudeState: filepath.Join(w.Home, ".claude.json")})
	t.Cleanup(func() { assert.NoError(t, server.coding.Close()) })
	router := newTestRouter(server)

	const cleanUp = "/api/coding/clean-up"
	target := "/api/coding/changes/" + w.Change.ID() + "/test"
	assert.Equal(t, http.StatusNotFound, codingRequestTo(router, http.MethodGet, "/api/coding/changes/change_99/test", "").Code)

	test := getCoding[CodingChangeTest](t, router, target)
	require.Nil(t, test.WhyNot)
	require.Len(t, test.Requests, 4)
	assert.Equal(t, "s3", *test.Requests[0].SessionId, "the newest first")
	assert.True(t, test.ShowsProblem)
	assert.Nil(t, test.Unseen)
	assert.Nil(t, test.Result)
	assert.Equal(t, []any{"crossrig changes test " + w.Change.ID(), 8, 24}, []any{*test.Command, *test.UsualRuns, *test.MostRuns})
	item := getCoding[CodingCleanUp](t, router, cleanUp).Done[0]
	assert.Nil(t, item.Test)
	assert.Nil(t, item.NoTest)

	report, err := json.Marshal(changetest.Report{
		Line: madeup.Line, Model: "claude-opus-5-6", Runs: 8, Verdict: &verdict.ChangeVerdict{Problem: verdict.Gone, Seen: 4, Without: 4, Kept: 4},
		Requests: []changetest.RequestResult{{Session: "s3", Without: changetest.Went{Word: changetest.Unclear}, With: changetest.Went{Word: changetest.Right}}, {}, {}, {}},
	})
	require.NoError(t, err)
	folder := filepath.Join(w.Data, changetest.FolderName, w.Change.ID(), "1")
	require.NoError(t, os.MkdirAll(folder, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "result.json"), report, 0o600))
	test = getCoding[CodingChangeTest](t, router, target)
	assert.Equal(t, "crossrig changes test "+w.Change.ID()+" --again", *test.Command)
	require.NotNil(t, test.Result)
	assert.Equal(t, CodingChangeTestAnswerToneGood, test.Result.Answer.Tone)
	assert.Len(t, test.Result.Says, 2)
	assert.Equal(t, []any{"s3", CodingChangeTestWordUnclear, CodingChangeTestWordRight}, []any{*test.Result.Requests[0].SessionId, test.Result.Requests[0].Without, test.Result.Requests[0].With})
	done := getCoding[CodingCleanUp](t, router, cleanUp).Done
	require.Len(t, done, 1)
	assert.Equal(t, &test.Result.Answer, done[0].Test)

	change := func(action, id string) CodingSetupResult {
		rec := codingRequestTo(router, http.MethodPut, cleanUp, `{"action":"`+action+`","ids":["`+id+`"]}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		result := decodeJSONBody[CodingSetupResults](t, rec).Results[0]
		require.True(t, result.Done, result.Problem)
		return result
	}
	change("bring_back", w.Change.ID())
	test = getCoding[CodingChangeTest](t, router, target)
	assert.Equal(t, "You took it back.", *test.WhyNot)
	assert.Nil(t, test.Command)
	assert.Empty(t, test.Requests)
	claims := getCoding[CodingClaimList](t, router, "/api/coding/claims").Claims
	open := slices.IndexFunc(claims, func(claim CodingClaim) bool { return claim.CanAdd })
	require.GreaterOrEqual(t, open, 0)
	require.NotNil(t, claims[open].File)
	path := *claims[open].Repository.Path + "/CLAUDE.md"
	assert.Equal(t, path, *claims[open].File, "with the home folder as ~")
	assert.Nil(t, claims[open].Checkout, "the main branch is open")
	project := filepath.Join(w.Home, strings.TrimPrefix(*claims[open].Repository.Path, "~"))
	out, err := exec.Command("git", "-C", project, "checkout", "-q", "-b", "fix/tides").CombinedOutput() //nolint:gosec // G204: a test.
	require.NoError(t, err, string(out))
	rules, err := os.ReadFile(filepath.Join(project, "CLAUDE.md"))
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(project, "CLAUDE.md")))
	claim := getCoding[CodingClaimDetail](t, router, "/api/coding/claims/"+claims[open].Id).Claim
	assert.Equal(t, &CodingCheckout{Branch: present("fix/tides")}, claim.Checkout)
	assert.True(t, *claim.FileIsNew)
	require.NoError(t, os.WriteFile(filepath.Join(project, "CLAUDE.md"), rules, 0o600))
	added := change("add_advice", w.Change.Subject)
	assert.Contains(t, getCoding[CodingCleanUp](t, router, cleanUp).Done[0].Says, "`"+path+"`")
	assert.Nil(t, getCoding[CodingChangeTest](t, router, "/api/coding/changes/"+*added.Change+"/test").Result, "its own test is another one")
}

// TestCodingChangeTest_Commits has too few requests, so small commits fill up the test, and it can't promise to show the problem.
func TestCodingChangeTest_Commits(t *testing.T) {
	w := madeup.New(t, madeup.Home(t, "../coding/skilltest/testdata"), 2, nil)
	for _, message := range []string{"Add a discount to the cart", "Round the price of the cart\n\nTo two digits."} {
		w.Write(t, "more.go", "package cart\n\n"+strings.Repeat("// "+message[:9]+"\n", 3))
		w.Commit(t, 0, message)
	}
	w.Close(t)
	t.Setenv("HOME", w.Home)
	server := NewServer(coding.NewService(filepath.Join(w.Data, "coding.db")))
	server.coding.Start(t.Context())
	server.coding.SetPlaces(&agentsetup.Places{ClaudeFolder: filepath.Join(w.Home, ".claude"), ClaudeState: filepath.Join(w.Home, ".claude.json")})
	t.Cleanup(func() { assert.NoError(t, server.coding.Close()) })
	router := newTestRouter(server)

	test := getCoding[CodingChangeTest](t, router, "/api/coding/changes/"+w.Change.ID()+"/test")
	require.Len(t, test.Requests, 4)
	assert.Equal(t, "s1", *test.Requests[0].SessionId)
	assert.Nil(t, test.Requests[0].Commit)
	commit := test.Requests[2]
	assert.Nil(t, commit.SessionId)
	assert.Regexp(t, "^[0-9a-f]{8}$", *commit.Commit)
	assert.Equal(t, "Round the price of the cart ...", *commit.Title)
	assert.False(t, test.ShowsProblem)
	assert.Contains(t, *test.Unseen, "Too few earlier sessions tell how often the problem comes up")

	// What the command would refuse is no offer of the page.
	w.Write(t, ".claude/settings.json", `{"permissions": {"additionalDirectories": ["/"]}}`)
	test = getCoding[CodingChangeTest](t, router, "/api/coding/changes/"+w.Change.ID()+"/test")
	assert.Nil(t, test.Command)
	assert.Contains(t, *test.WhyNot, "The test can't be locked in: permissions.additionalDirectories in ~/shop/.claude/settings.json")
	assert.Equal(t, test.WhyNot, getCoding[CodingCleanUp](t, router, "/api/coding/clean-up").Done[0].NoTest)
	require.NoError(t, os.RemoveAll(filepath.Join(w.Project, ".claude")))

	change := func(action, id string) CodingSetupResult {
		rec := codingRequestTo(router, http.MethodPut, "/api/coding/clean-up", `{"action":"`+action+`","ids":["`+id+`"]}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSONBody[CodingSetupResults](t, rec).Results[0]
	}
	change("bring_back", w.Change.ID())
	added := change("add_advice", w.Change.Subject)
	require.True(t, added.Done, added.Problem)
}

// TestCodingChangeTest_Button starts and stops a test as the page does. The Claude Code is a script, and a run waits until
// the test is stopped.
func TestCodingChangeTest_Button(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no agent starts on Windows")
	}
	keyring.MockInit()
	w := madeup.New(t, madeup.Home(t, "../coding/skilltest/testdata"), 4, nil)
	w.Close(t)
	bin, signedIn := filepath.Join(w.Home, "bin"), filepath.Join(w.Home, "signed-in")
	require.NoError(t, os.MkdirAll(bin, 0o700))
	program := "#!/bin/sh\nif [ \"$1\" = auth ]; then [ -f '" + signedIn + "' ] && echo '{\"loggedIn\": true, \"authMethod\": \"claude.ai\"}'; exit 0; fi\nexec sleep 60\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "claude"), []byte(program), 0o700)) //nolint:gosec // G306: a program.
	for name, value := range map[string]string{
		"HOME": w.Home, "PATH": bin + ":" + os.Getenv("PATH"), "XDG_CACHE_HOME": "", "ANTHROPIC_API_KEY": "", "ANTHROPIC_AUTH_TOKEN": "",
		"ANTHROPIC_BASE_URL": "", "CLAUDE_CONFIG_DIR": "", "CLAUDE_CODE_OAUTH_TOKEN": "",
	} {
		t.Setenv(name, value)
	}
	server := NewServer(coding.NewService(filepath.Join(w.Data, "coding.db")))
	server.coding.Start(t.Context())
	server.coding.SetPlaces(&agentsetup.Places{Home: w.Home, ClaudeFolder: filepath.Join(w.Home, ".claude"), ClaudeState: filepath.Join(w.Home, ".claude.json")})
	router := newTestRouter(server)
	target := "/api/coding/changes/" + w.Change.ID() + "/test"
	send := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:4711"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	refused := func(rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		assert.Equal(t, status, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"`+code+`"`)
	}
	const start = `{"action":"start","most_runs":24}`
	refused(send(start), http.StatusConflict, "coding_no_helper") // As with CROSSRIG_AI_DISABLED.
	server.useHelpers(filepath.Join(w.Data, "credentials.json"))
	t.Cleanup(func() {
		server.helpers.Close()
		assert.NoError(t, server.coding.Close())
	})
	refused(codingRequestTo(router, http.MethodPut, target, start), http.StatusForbidden, "remote_change")
	refused(send(`{"action":"start"}`), http.StatusBadRequest, "invalid_request")
	refused(send(`{"action":"walk"}`), http.StatusBadRequest, "invalid_request")
	refused(send(start), http.StatusConflict, "coding_no_helper")
	require.NoError(t, server.helpers.key.Set(t.Context(), "sk-ant-12345678"))
	server.helpers.claude.Forget()
	refused(send(start), http.StatusConflict, "coding_no_helper") // The runs would not get this key.
	require.NoError(t, os.WriteFile(signedIn, nil, 0o600))
	server.helpers.claude.Forget()
	refused(send(`{"action":"start","most_runs":8}`), http.StatusConflict, "coding_test_changed")
	refused(send(`{"action":"go_on"}`), http.StatusConflict, "coding_test_changed")

	begin := func() {
		t.Helper()
		rec := send(start)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		test := decodeJSONBody[CodingChangeTest](t, rec)
		require.NotNil(t, test.Working)
		assert.Equal(t, Checking, test.Working.Phase)
		assert.Nil(t, test.Command)
		assert.Equal(t, []any{4, 8, 24, "claude-opus-5-6"}, []any{len(test.Requests), *test.UsualRuns, *test.MostRuns, *test.Model})
		assert.True(t, *getCoding[CodingCleanUp](t, router, "/api/coding/clean-up").Done[0].TestRuns)
		refused(send(start), http.StatusConflict, "coding_test_running")
	}
	isOver := func() bool { return getCoding[CodingChangeTest](t, router, target).Working == nil }
	begin()
	require.Equal(t, http.StatusOK, send(`{"action":"stop"}`).Code)
	require.Eventually(t, isOver, time.Minute, 20*time.Millisecond)
	test := getCoding[CodingChangeTest](t, router, target)
	assert.Nil(t, test.NoResult, "the person stopped it")
	assert.Nil(t, test.PausedRuns)
	assert.NotNil(t, test.Command)

	begin() // Taking the line back stops its test, because no page shows that any more.
	rec := codingRequestTo(router, http.MethodPut, "/api/coding/clean-up", `{"action":"bring_back","ids":["`+w.Change.ID()+`"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Eventually(t, isOver, time.Minute, 20*time.Millisecond)
	assert.Equal(t, "You took it back.", *getCoding[CodingChangeTest](t, router, target).WhyNot)
	refused(send(start), http.StatusConflict, "coding_test_changed")
}

// TestCodingChangeTest_ButtonCodex starts a test of a line for Codex, without any Claude Code. The Codex is a script.
func TestCodingChangeTest_ButtonCodex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no agent starts on Windows")
	}
	keyring.MockInit()
	w := madeup.NewCodex(t, madeup.Home(t, "../coding/skilltest/testdata"), 4)
	w.Close(t)
	bin := filepath.Join(w.Home, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o700))
	for _, name := range []string{"git", "sh", "sleep"} { // No agent of this computer.
		program, err := exec.LookPath(name)
		require.NoError(t, err)
		require.NoError(t, os.Symlink(program, filepath.Join(bin, name)))
	}
	for name, value := range map[string]string{
		"HOME": w.Home, "PATH": bin, "XDG_CACHE_HOME": "", "CODEX_HOME": "", "OPENAI_API_KEY": "", "ANTHROPIC_API_KEY": "",
	} {
		t.Setenv(name, value)
	}
	server := NewServer(coding.NewService(filepath.Join(w.Data, "coding.db")))
	server.coding.Start(t.Context())
	server.coding.SetPlaces(&agentsetup.Places{Home: w.Home, ClaudeFolder: filepath.Join(w.Home, ".claude"), ClaudeState: filepath.Join(w.Home, ".claude.json")})
	router := newTestRouter(server)
	target := "/api/coding/changes/" + w.Change.ID() + "/test"
	send := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:4711"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	assert.Nil(t, getCoding[CodingChangeTest](t, router, target).Price, "nothing can start it here")
	server.useHelpers(filepath.Join(w.Data, "credentials.json"))
	t.Cleanup(func() {
		server.helpers.Close()
		assert.NoError(t, server.coding.Close())
	})
	test := getCoding[CodingChangeTest](t, router, target)
	require.NotNil(t, test.Price)
	assert.Contains(t, *test.Price, "The runs use your own Codex")
	assert.Equal(t, madeup.CodexModel, *test.Model)

	const start = `{"action":"start","most_runs":24}`
	rec := send(start)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "Crossrig finds no `codex` on the PATH")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o700)) //nolint:gosec // G306: a program.
	rec = send(start)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	test = decodeJSONBody[CodingChangeTest](t, rec)
	require.NotNil(t, test.Working)
	assert.NotNil(t, test.Price)
	require.Equal(t, http.StatusOK, send(`{"action":"stop"}`).Code)
	require.Eventually(t, func() bool { return getCoding[CodingChangeTest](t, router, target).Working == nil }, time.Minute, 20*time.Millisecond)
	assert.Nil(t, getCoding[CodingChangeTest](t, router, target).NoResult, "the person stopped it")
}
