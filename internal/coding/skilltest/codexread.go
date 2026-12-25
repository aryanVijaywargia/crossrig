package skilltest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/shell"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/price"
)

// codexEvent is a line of codex exec --json.
type codexEvent struct {
	Type    string    `json:"type"`
	Item    codexItem `json:"item"`
	Message string    `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage struct {
		Input      int64 `json:"input_tokens"`
		Cached     int64 `json:"cached_input_tokens"`
		CacheWrite int64 `json:"cache_write_input_tokens"`
		Output     int64 `json:"output_tokens"`
	} `json:"usage"`
}

type codexItem struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Message  string `json:"message"`
	Command  string `json:"command"`
	Output   string `json:"aggregated_output"`
	ExitCode *int   `json:"exit_code"`
	Status   string `json:"status"`
	Changes  []struct {
		Path string `json:"path"`
	} `json:"changes"`
}

// deniedText is all that Codex says of a command that failed and whose output has words such as "permission denied".
const deniedText = "Command denied by sandbox"

// readCodex reads the output of a run. Its calls are in the order in which they began: a check that began before a change says
// nothing about it.
func readCodex(from io.Reader, expect *Expect) (*Attempt, error) {
	a, hasStart, hasEnd := &Attempt{}, false, false
	broken := func(reason Broken, why string) {
		a.broken = append(a.broken, reason)
		if a.Why == "" {
			a.Why = why
		}
	}
	lines := bufio.NewScanner(from)
	lines.Buffer(nil, 64<<20)
	for lines.Scan() {
		var e codexEvent
		if json.Unmarshal(lines.Bytes(), &e) != nil { // The last line of a stopped run can be half of one.
			continue
		}
		switch e.Type {
		case "thread.started":
			hasStart = true
		case "item.started", "item.completed":
			a.Turns, a.isWaiting = 1, false // It does not say how often the model answered.
			item := &e.Item
			switch item.Type {
			case "agent_message":
				a.Answer = item.Text
			case "mcp_tool_call", "web_search":
				broken(NotLocked, "it used a tool that it must not have: "+item.Type)
			case "collab_tool_call":
				broken(Stopped, "it started another agent, whose work nobody sees")
			case "error":
				if model, isOther := strings.CutPrefix(item.Message, "model rerouted: "); isOther {
					broken(OtherModel, model)
				}
			case "command_execution", "file_change":
				a.addCodex(item, expect, e.Type == "item.completed")
			}
		case "error": // Also while it tries again.
			a.isWaiting = true
		case "turn.failed":
			hasEnd = true
			a.failedCodex(e.Error.Message)
		case "turn.completed":
			hasEnd, a.End = true, EndDone
			a.Tokens = Tokens{Input: max(0, e.Usage.Input-e.Usage.Cached-e.Usage.CacheWrite), CacheRead: e.Usage.Cached, CacheWrite: e.Usage.CacheWrite, Output: e.Usage.Output}
			a.Dollars = codexDollars(expect.Model, &a.Tokens)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("read the output of the run: %w", err)
	}
	a.Calls = slices.DeleteFunc(a.Calls, func(call *Call) bool { return !call.isBack }) // Nobody knows how they ended.
	switch {
	case !hasStart:
		a.broken = append(a.broken, Failed)
	case !hasEnd:
		a.broken = append(a.broken, NoResult)
	}
	a.choose()
	return a, nil
}

// addCodex adds the calls of an item when it begins, and what they came to when it is done.
func (a *Attempt) addCodex(item *codexItem, expect *Expect, isDone bool) {
	var calls []*Call
	if item.Type == "file_change" {
		for _, change := range item.Changes {
			calls = append(calls, &Call{Tool: "apply_patch", File: change.Path, Failed: item.Status != "completed", id: item.ID, isBack: isDone})
		}
	} else {
		calls = []*Call{{
			Tool: "exec_command", Line: insideShell(item.Command), Output: item.Output, ExitCode: item.ExitCode,
			Failed: item.Status != "completed" || item.ExitCode != nil && *item.ExitCode != 0, id: item.ID, isBack: isDone,
		}}
	}
	at := slices.IndexFunc(a.Calls, func(call *Call) bool { return call.id == item.ID && !call.isBack })
	if at < 0 {
		at = len(a.Calls)
	}
	a.Calls = slices.DeleteFunc(a.Calls, func(call *Call) bool { return call.id == item.ID && !call.isBack })
	a.Calls = slices.Insert(a.Calls, at, calls...)
	if !isDone || item.Type == "file_change" {
		return
	}
	if item.Status == "declined" || item.Output == deniedText {
		a.Refused++
	}
	if !expect.With && slices.ContainsFunc(expect.Lines, func(line string) bool { return strings.Contains(item.Output, line) }) {
		a.broken = append(a.broken, Leaked)
	}
}

func (a *Attempt) failedCodex(why string) {
	a.Why = why
	reason := Stopped
	if isPaid := noCredit.MatchString(why); isPaid || (notNow.MatchString(why) || codexNotNow.MatchString(why)) && !tooMuch.MatchString(why) {
		reason = Failed
		if isPaid || atLimit.MatchString(why) {
			a.Limit, a.isAtLimit = why, true
		}
	}
	a.broken = append(a.broken, reason)
}

// insideShell is the command of the agent. Codex names the shell that it started for it too.
func insideShell(command string) string {
	words, err := shell.Fields(command, func(string) string { return "" })
	if err == nil && len(words) == 3 && (words[1] == "-c" || words[1] == "-lc") {
		return words[2]
	}
	return command
}

// codexDollars is what an API key would pay. The count is that of all answers together, so the price is that of short ones: a
// long prompt can cost more with some models.
func codexDollars(model string, all *Tokens) float64 {
	const short = 100_000
	parts := (all.Input+all.CacheRead+all.CacheWrite)/short + 1
	is := price.Of(&agentlog.Step{Name: model, Tokens: agentlog.Tokens{
		Input: all.Input / parts, CacheRead: all.CacheRead / parts, CacheWrite: all.CacheWrite / parts, Output: all.Output / parts,
	}})
	if is == nil {
		return 0
	}
	return float64(*is*parts) / 1e9
}
