package coding

import (
	"log/slog"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/antigravity"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/claudecode"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/codex"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/cursor"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/grok"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/opencode"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/pi"
)

// LocalHistories returns the histories that the agents of this user write.
func LocalHistories() (histories []agentlog.History) {
	add := func(history agentlog.History, err error) {
		if err != nil { // The rest of the server works without a home folder.
			slog.Warn("coding_no_history", "err", err)
			return
		}
		histories = append(histories, history)
	}
	add(historyIn(claudecode.DefaultFolder, claudecode.NewHistory))
	add(historyIn(codex.DefaultFolder, codex.NewHistory))
	add(historyIn(opencode.DefaultPlaces, opencode.NewHistory))
	add(historyIn(antigravity.DefaultFolder, antigravity.NewHistory))
	add(historyIn(pi.DefaultFolder, pi.NewHistory))
	add(historyIn(grok.DefaultFolder, grok.NewHistory))
	add(historyIn(cursor.DefaultFolder, cursor.NewHistory))
	return histories
}

func historyIn[P any, H agentlog.History](find func() (P, error), read func(P) H) (agentlog.History, error) {
	place, err := find()
	if err != nil {
		return nil, err
	}
	return read(place), nil
}
