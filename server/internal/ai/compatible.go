package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	// Reasoning models spend part of this budget before they answer.
	maxAnswerTokens  = 4096
	maxResponseBytes = 1 << 20
)

// Compatible talks to a server exposing the chat completions API of OpenAI,
// which Gemini and Ollama also do.
type Compatible struct {
	// BaseURL ends before /chat/completions.
	BaseURL string
	Model   string
}

// A redirect could carry the key to another host.
var noRedirect = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Generate implements Provider.
func (c Compatible) Generate(ctx context.Context, r Request) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model":                 c.Model,
		"max_completion_tokens": maxAnswerTokens,
		"messages":              []message{{"system", r.Instructions}, {"user", r.Input}},
	})
	if err != nil {
		return "", fmt.Errorf("encode model request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build model request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if r.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+r.APIKey)
	}
	response, err := noRedirect.Do(request)
	if err != nil {
		return "", fmt.Errorf("%w: %w", Unavailable, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return "", statusFailure(response.StatusCode)
	}
	var answer struct {
		Choices []struct {
			Message      message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&answer); err != nil || len(answer.Choices) == 0 {
		return "", fmt.Errorf("%w: unreadable answer", Unavailable)
	}
	switch choice := answer.Choices[0]; choice.FinishReason {
	case "length":
		return "", Truncated
	case "content_filter":
		return "", Refused
	default:
		return choice.Message.Content, nil
	}
}
