package madeup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// CodexModel is the model of the made-up sessions of Codex.
const CodexModel = "gpt-6.2-sol"

// codexSession is session for Codex, whose model runs each command from a program.
func (w *World) codexSession(t testing.TB, number, daysAgo int, prompt string, calls ...call) {
	t.Helper()
	type record = map[string]any
	var text strings.Builder
	at, lines := time.Now().AddDate(0, 0, -daysAgo), 0
	id, turn := fmt.Sprintf("01990000-0000-7000-8000-%012d", number), fmt.Sprintf("01990000-0000-7000-9000-%012d", number)
	add := func(kind string, payload record) {
		at = at.Add(time.Second)
		data, err := json.Marshal(record{"timestamp": at.UTC().Format("2006-01-02T15:04:05.000Z"), "ordinal": lines, "type": kind, "payload": payload})
		require.NoError(t, err)
		lines++
		text.Write(append(data, '\n'))
	}
	item := func(is record) {
		add("event_msg", record{
			"type": "item_completed", "thread_id": id, "turn_id": turn, "item": is, "started_at_ms": at.UnixMilli(), "completed_at_ms": at.UnixMilli(),
		})
	}
	said := func(role, kind, text string) record {
		return record{"type": "message", "role": role, "content": []any{record{"type": kind, "text": text}}}
	}
	add("session_meta", record{
		"id": id, "timestamp": at.UTC().Format(time.RFC3339), "cwd": w.Project, "originator": "codex-tui", "cli_version": "0.179.0", "source": "cli",
		"thread_source": "user", "model_provider": "openai", "git": record{"branch": "gone"},
	})
	add("event_msg", record{"type": "task_started", "turn_id": turn, "started_at": at.Unix()})
	add("turn_context", record{"turn_id": turn, "cwd": w.Project, "model": CodexModel, "approval_policy": "on-request"})
	add("response_item", said("user", "input_text", prompt))
	item(record{"type": "UserMessage", "id": "item_1", "content": []any{record{"type": "text", "text": prompt}}})
	for i, c := range calls {
		callID, itemID := fmt.Sprintf("call_%d_%d", number, i), fmt.Sprintf("exec-%d-%d", number, i)
		quoted, err := json.Marshal(c.line)
		require.NoError(t, err)
		program := "const r = await tools.exec_command({cmd:" + string(quoted) + "}); text(r.output)"
		done := record{
			"type": "CommandExecution", "id": itemID, "command": []string{"/bin/bash", "-lc", c.line}, "source": "unified_exec_startup",
			"status": "completed", "aggregated_output": c.output, "exit_code": 0,
		}
		if c.line == "" {
			program = `text(await tools.apply_patch("*** Begin Patch\n*** Update File: cart.go\n*** End Patch"))`
			done = record{
				"type": "FileChange", "id": itemID, "status": "completed", "stdout": c.output,
				"changes": record{filepath.Join(w.Project, "cart.go"): record{"type": "update"}},
			}
		}
		add("response_item", record{"type": "custom_tool_call", "call_id": callID, "name": "exec", "input": program})
		usage := record{"input_tokens": 100, "cached_input_tokens": 0, "output_tokens": 10, "total_tokens": 110}
		add("token_usage_record", record{"thread_id": id, "turn_id": turn, "response_id": "resp_" + callID, "model": CodexModel, "usage": usage})
		item(done)
		add("response_item", record{"type": "custom_tool_call_output", "call_id": callID, "output": []any{
			record{"type": "input_text", "text": "Script completed\nWall time 1.5 seconds\nOutput:\n"}, record{"type": "input_text", "text": c.output},
		}})
	}
	add("response_item", said("assistant", "output_text", "Done."))
	add("event_msg", record{"type": "task_complete", "turn_id": turn, "last_agent_message": "Done."})
	folder := filepath.Join(w.Home, "history", "sessions", at.UTC().Format("2006/01/02"))
	require.NoError(t, os.MkdirAll(folder, 0o700))
	name := "rollout-" + at.UTC().Format("2006-01-02T15-04-05") + "-" + id + ".jsonl"
	require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(text.String()), 0o600))
}
