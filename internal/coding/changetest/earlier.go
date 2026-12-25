package changetest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skillsuite"
	"github.com/aryanvijaywargia/crossrig/internal/coding/skilltest"
)

// Earlier is what the starts of a test left in the data of Crossrig.
type Earlier struct {
	// Last is the report of the last finished one, or nil.
	Last *Report
	// Paused is there for one that can go on.
	Paused *Paused
	// Why says why the last start came to no result, or "".
	Why string
	// Again is true when the next start has to be a new test: the last one is finished, can't go on, or tried all tasks.
	Again bool
}

// Paused is a test with some of its runs done.
type Paused struct {
	Done     int
	Model    string
	Requests []Request
}

// EarlierOf reads it for the test of a change.
func EarlierOf(ctx context.Context, data string, change *coding.SetupChange) (*Earlier, error) {
	folder := folderOf(data, change)
	e := &Earlier{}
	var err error
	if e.Last, err = Last(data, change); err != nil {
		return nil, err
	}
	started, done, err := pausedIn(folder)
	if err != nil {
		return nil, err
	}
	if started != "" {
		var isOther bool
		if e.Paused, isOther = pausedOf(ctx, started, change); e.Paused != nil {
			e.Paused.Done = done
			return e, nil
		}
		if isOther {
			e.Why, e.Again = "The last test can't go on: "+whyOtherRule+".", true
			return e, nil
		}
	}
	last, err := lastStart(folder)
	if err != nil {
		return nil, err
	}
	report, over, err := endOf(filepath.Join(folder, strconv.Itoa(last)))
	if err != nil {
		return nil, err
	}
	why, isAll, err := noStart(data, change)
	if err != nil {
		return nil, err
	}
	if e.Why = why; over != "" && why == "" {
		e.Why = "The last test can't go on: " + over + "."
	}
	e.Again = report != nil || over != "" || isAll
	return e, nil
}

// pausedOf is nil for a test that Prepare would not go on with. isOther is true when another rule judged its runs.
func pausedOf(ctx context.Context, started string, change *coding.SetupChange) (_ *Paused, isOther bool) {
	data, err := os.ReadFile(filepath.Join(started, planName)) //nolint:gosec // G304: in the folder of Crossrig.
	var was plan
	if err != nil || json.Unmarshal(data, &was) != nil || was.Line != lineOf(change) {
		return nil, false
	}
	if was.Rule != rule {
		return nil, true
	}
	for i := range was.Requests {
		if r := &was.Requests[i]; r.Change != "" {
			r.text = skilltest.ChangeText(ctx, change.Project, r.Change)
		}
	}
	return &Paused{Model: was.Model, Requests: was.Requests}, false
}

// Command starts the test in a terminal, goes on with it, or starts a new one.
func (e *Earlier) Command(change *coding.SetupChange) string {
	command := Command(change)
	if e.Paused != nil && e.Paused.Model != skillsuite.Model {
		command += fmt.Sprintf(" --model %s", e.Paused.Model)
	}
	if e.Again {
		command += " --again"
	}
	return command
}
