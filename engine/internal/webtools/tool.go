// Package webtools holds the web fetch and web search tools the engine runs:
// fact-book URL capture and the built-in agent's Aside search. Taken from
// github.com/devlikebear/tars v0.77.1 (pkg/tools, MIT), trimmed to these two.
package webtools

import (
	"context"
	"encoding/json"
	"fmt"
)

type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type Result struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"is_error,omitempty"`
}

func (r Result) Text() string {
	if len(r.Content) == 0 {
		return ""
	}
	out := ""
	for i, block := range r.Content {
		if block.Text == "" {
			continue
		}
		if out != "" && i > 0 {
			out += "\n"
		}
		out += block.Text
	}
	return out
}

type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Execute     func(ctx context.Context, params json.RawMessage) (Result, error)
}

// JSONTextResult marshals a value to JSON text and wraps it in a Result.
func JSONTextResult(value any, isError bool) Result {
	raw, err := json.Marshal(value)
	if err != nil {
		return Result{
			Content: []ContentBlock{
				{Type: "text", Text: fmt.Sprintf("marshal result failed: %v", err)},
			},
			IsError: true,
		}
	}
	return Result{
		Content: []ContentBlock{
			{Type: "text", Text: string(raw)},
		},
		IsError: isError,
	}
}

func resolvePositiveBoundedInt(defaultValue, maxValue int, override *int) int {
	value := defaultValue
	if override != nil {
		value = *override
	}
	if value <= 0 {
		value = defaultValue
	}
	if maxValue > 0 && value > maxValue {
		value = maxValue
	}
	return value
}
