package api

import (
	"context"
	"errors"
	"net/http"
	"os/exec"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/answers"
	"github.com/aryanvijaywargia/crossrig/internal/coding/changetest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/helper"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
	"github.com/aryanvijaywargia/crossrig/internal/coding/verdict"
)

// GetCodingChangeTest handles GET /api/coding/changes/{id}/test.
func (s *Server) GetCodingChangeTest(w http.ResponseWriter, r *http.Request, id string) {
	s.readCoding(w, func(db *coding.DB) (any, error) {
		change, err := db.SetupChange(r.Context(), id)
		if err != nil {
			return nil, err
		}
		answer := CodingChangeTest{Requests: []CodingChangeTestRequest{}}
		earlier, err := changetest.EarlierOf(r.Context(), s.coding.Folder(), change)
		if err != nil {
			return nil, err
		}
		if earlier.Last != nil {
			answer.Result = codingChangeTestResult(earlier.Last)
		}
		if s.helpers != nil {
			working, problem := s.helpers.tests.Now(id)
			if working != nil { // The look for the tasks takes seconds, and the page asks all the time now.
				answer.offer(working.Requests, working.Model, working.Unseen, working.Price)
				answer.Working = codingChangeTestWork(working)
				return answer, nil
			}
			answer.NoResult = present(homePaths(problem))
		}
		if answer.NoResult == nil {
			answer.NoResult = present(homePaths(earlier.Why))
		}
		place := changetest.PlaceOf(s.coding.Folder())
		offer, err := changetest.Look(r.Context(), db, place, change)
		if errors.Is(err, changetest.ErrNoTest) {
			answer.WhyNot = present(homePaths(changetest.WhyNot(err)))
			return answer, nil
		}
		if err != nil {
			return nil, err
		}
		command := earlier.Command(change)
		answer.Command = &command
		test := changetest.Open(place, change, offer)
		price := test.Price()
		if s.helpers == nil { // Then no button can start it.
			price = ""
		}
		if paused := earlier.Paused; paused != nil {
			answer.PausedRuns = &paused.Done
			answer.offer(paused.Requests, paused.Model, offer.Unseen, price)
		} else {
			answer.offer(offer.Requests, test.Model, offer.Unseen, price)
		}
		return answer, nil
	})
}

// offer says what the runs would be, or are.
func (t *CodingChangeTest) offer(requests []changetest.Request, model, unseen, price string) {
	usual, most := verdict.ChangeRuns(len(requests))
	t.UsualRuns, t.MostRuns, t.Model, t.ShowsProblem, t.Unseen = &usual, &most, present(model), unseen == "", present(unseen)
	t.Price = present(price)
	t.Requests = mapAll(requests, func(request *changetest.Request) CodingChangeTestRequest {
		one := CodingChangeTestRequest{SessionId: present(request.Session), At: request.At}
		if request.Change != "" {
			one.Commit, one.Title = present(request.ID()), present(request.Title())
		}
		return one
	})
}

func codingChangeTestWork(is *changetest.Working) *CodingChangeTestWork {
	return &CodingChangeTestWork{
		Phase: CodingChangeTestWorkPhase(is.Phase), StartedAt: is.StartedAt, Says: present(homePaths(is.Says)), RunsDone: is.Done, RunsOf: is.Of,
	}
}

// ChangeCodingChangeTest handles PUT /api/coding/changes/{id}/test.
func (s *Server) ChangeCodingChangeTest(w http.ResponseWriter, r *http.Request, id string) {
	if !s.mayUseHelpers(w, r) {
		return
	}
	var body CodingChangeTestAction
	if !decodeJSONRequest(w, r, &body) {
		return
	}
	most := valueOf(body.MostRuns)
	switch {
	case body.Action == CodingChangeTestActionActionStart && most < 1:
		writeError(w, http.StatusBadRequest, "invalid_request", "most_runs has the number of runs that the user agreed to.")
		return
	case s.helpers == nil:
		writeError(w, http.StatusConflict, "coding_no_helper", "This Crossrig starts no agents, because CROSSRIG_AI_DISABLED is set. Start the test in a terminal.")
		return
	}
	var err error
	switch body.Action {
	case CodingChangeTestActionActionStart:
		err = s.helpers.tests.Start(r.Context(), id, changetest.Agreed{
			MostRuns: most, ShowsProblem: body.ShowsProblem == nil || *body.ShowsProblem, Again: valueOf(body.Again),
		})
	case CodingChangeTestActionActionGoOn:
		err = s.helpers.tests.GoOn(id)
	case CodingChangeTestActionActionStop:
		s.helpers.tests.Stop(id)
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "action is start, go_on or stop.")
		return
	}
	if err != nil {
		writeChangeTestError(w, err)
		return
	}
	s.GetCodingChangeTest(w, r, id)
}

// errNoCodex and errNoModel report why a test of a line for Codex can't start here.
var (
	errNoCodex = errors.New("there is no codex on the PATH")
	errNoModel = errors.New("the model of Codex is not known")
)

// giveAgent lets the agent of the line do the runs of a test, with its own sign-in: the key in Crossrig is only for its
// repairs. Codex can't say without a model if the sign-in works, so the price of the test tells the person.
func (h *codingHelpers) giveAgent(ctx context.Context, t *changetest.Test) error {
	helper.UsePersonPath(ctx)
	if t.Change.Agent == agentlog.Codex {
		program, err := exec.LookPath(changetest.Program(t.Change))
		switch {
		case err != nil:
			return errNoCodex
		case t.Model == "":
			return errNoModel
		}
		t.Use(program)
		return nil
	}
	status, err := h.claude.Status(ctx)
	if err != nil {
		return err
	}
	if status.State != helper.Ready || status.KeySource == helper.KeyOfCrossrig {
		return helper.ErrNotReady
	}
	t.Use(h.claude.Program())
	return nil
}

func writeChangeTestError(w http.ResponseWriter, err error) {
	conflict := func(code, message string) { writeError(w, http.StatusConflict, code, message) }
	switch {
	case errors.Is(err, changetest.ErrOneRuns):
		conflict("coding_test_running", "A test of a line runs already. Wait until it is done, or stop it.")
	case errors.Is(err, skilltest.ErrBusy):
		conflict("coding_test_running", "This test runs already, in a terminal or in another Crossrig. Load the page again when it is done.")
	case errors.Is(err, changetest.ErrMoreRuns), errors.Is(err, changetest.ErrNotWaiting):
		conflict("coding_test_changed", "The test is another one now. Load the page again and look at it.")
	case errors.Is(err, changetest.ErrNoTest):
		conflict("coding_test_changed", homePaths(changetest.WhyNot(err)))
	case errors.Is(err, errNoCodex):
		conflict("coding_no_helper", "Crossrig finds no `codex` on the PATH, and the runs need it. Install Codex, or start Crossrig in a terminal in which `codex` works.")
	case errors.Is(err, errNoModel):
		conflict("coding_no_helper", "Crossrig can't see which model your Codex uses. Start the test in a terminal, and name the model with `--model`.")
	case errors.Is(err, helper.ErrNotReady):
		conflict("coding_no_helper", "Claude Code is not signed in on this computer. Run `claude` in a terminal and sign in. An API key that is stored in Crossrig does not work for a test.")
	case errors.Is(err, coding.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "There is no such change.")
	default:
		writeCodingError(w, err)
	}
}

func codingChangeTestResult(r *changetest.Report) *CodingChangeTestResult {
	return &CodingChangeTestResult{
		Answer: *codingChangeTestAnswer(r), Says: r.Says(), RightMeans: r.RightMeans(), Model: r.Model, Runs: r.Runs,
		Requests: mapAll(r.Requests, func(request *changetest.RequestResult) CodingChangeTestRow {
			return CodingChangeTestRow{
				SessionId: present(request.Session), Commit: present(changetest.ShortID(request.Change)), At: request.At,
				Without: CodingChangeTestWord(request.Without.Word), With: CodingChangeTestWord(request.With.Word),
			}
		}),
	}
}

func codingChangeTestAnswer(r *changetest.Report) *CodingChangeTestAnswer {
	headline, tone := r.Headline()
	return &CodingChangeTestAnswer{Headline: headline, Tone: CodingChangeTestAnswerTone(tone), FinishedAt: r.FinishedAt}
}

// codingTested gives each added line the answer of its last test, or why there can be none.
func (s *Server) codingTested(ctx context.Context, db *coding.DB, items []answers.SetupItem) ([]CodingSetupItem, error) {
	mapped, place := mapAll(items, codingSetupItem), changetest.PlaceOf(s.coding.Folder())
	for i := range items {
		change := items[i].Added()
		if change == nil {
			continue
		}
		last, err := changetest.Last(s.coding.Folder(), change)
		if err != nil {
			return nil, err
		}
		if last != nil {
			mapped[i].Test = codingChangeTestAnswer(last)
		}
		if s.helpers != nil {
			if working, _ := s.helpers.tests.Now(change.ID()); working != nil {
				mapped[i].TestRuns = present(true)
				continue
			}
		}
		if err := changetest.CanTest(ctx, db, place, change); errors.Is(err, changetest.ErrNoTest) {
			mapped[i].NoTest = present(homePaths(changetest.WhyNot(err)))
		} else if err != nil {
			return nil, err
		}
	}
	return mapped, nil
}
