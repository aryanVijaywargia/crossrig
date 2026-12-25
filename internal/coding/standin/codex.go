package standin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
)

// codexTool is a tool, or a group of them.
type codexTool struct {
	Name  string      `json:"name"`
	Tools []codexTool `json:"tools"`
}

func namesOf(tools []codexTool) (names []string) {
	for i := range tools {
		if tools[i].Name != "" {
			names = append(names, tools[i].Name)
		}
		names = append(names, namesOf(tools[i].Tools)...)
	}
	return names
}

// answerCodex is answer for Codex, which asks the Responses API.
func (s *Script) answerCodex(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Instructions string            `json:"instructions"`
		Tools        []codexTool       `json:"tools"`
		Input        []json.RawMessage `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	turn, names := 0, namesOf(request.Tools)
	s.Said = request.Instructions
	for _, raw := range request.Input {
		s.Said += string(raw)
		var item struct {
			Type   string          `json:"type"`
			ID     string          `json:"call_id"`
			Output json.RawMessage `json:"output"`
			Tools  []codexTool     `json:"tools"` // Some models get them here.
		}
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		names = append(names, namesOf(item.Tools)...)
		switch item.Type {
		case "function_call", "custom_tool_call":
			turn++
		case "function_call_output", "custom_tool_call_output":
			s.Answers[item.ID] = textOf(item.Output)
		}
	}
	s.Tools = names
	item := map[string]any{"type": "message", "role": "assistant", "id": "msg", "content": []any{map[string]any{"type": "output_text", "text": "Done."}}}
	if turn < len(s.steps) {
		is := &s.steps[turn]
		if is.Next != nil {
			is.Input = is.Next(s.Answers[fmt.Sprint(turn-1)])
		}
		item = codexCall(is, names)
		item["call_id"] = fmt.Sprint(turn)
	}
	WriteCodexEvents(w, turn, item)
}

// codexCall is a call of a tool. Some models have only one tool, exec, that runs a program, and the others are in there.
func codexCall(is *Step, names []string) map[string]any {
	input, _ := json.Marshal(is.Input) //nolint:errchkjson // Only maps, texts and numbers.
	if is.Text != "" {
		input, _ = json.Marshal(is.Text) //nolint:errchkjson // As above.
	}
	switch {
	case !slices.Contains(names, is.Tool) && slices.Contains(names, "exec"):
		return map[string]any{
			"type": "custom_tool_call", "name": "exec",
			"input": fmt.Sprintf("const r = await tools.%s(%s); text(typeof r === 'string' ? r : r.output ?? JSON.stringify(r))", is.Tool, input),
		}
	case is.Text != "":
		return map[string]any{"type": "custom_tool_call", "name": is.Tool, "input": is.Text}
	}
	return map[string]any{"type": "function_call", "name": is.Tool, "arguments": string(input)}
}

// WriteCodexEvents writes one answer of the Responses API with one item, as events.
func WriteCodexEvents(w http.ResponseWriter, turn int, item map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(kind string, fields map[string]any) {
		fields["type"] = kind
		data, _ := json.Marshal(fields) //nolint:errchkjson // Only maps, texts and numbers.
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data)
	}
	id := fmt.Sprintf("resp_%d", turn)
	event("response.created", map[string]any{"response": map[string]any{"id": id}})
	event("response.output_item.done", map[string]any{"item": item})
	event("response.completed", map[string]any{"response": map[string]any{"id": id, "usage": map[string]any{
		"input_tokens": 100, "input_tokens_details": map[string]int{"cached_tokens": 40},
		"output_tokens": 10, "output_tokens_details": map[string]int{"reasoning_tokens": 0}, "total_tokens": 110,
	}}})
}
