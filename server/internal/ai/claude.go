package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultClaudeModel is used when the administrator names none.
const DefaultClaudeModel = "claude-opus-5-6"

// Thinking counts against this budget.
const maxClaudeTokens = 16000

// Models that take an effort level and can hand a declined request to another.
// Older ones reject both settings.
var recentClaudeModels = []string{
	DefaultClaudeModel, "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-6",
	"claude-sonnet-5-5", "claude-fable-5-2", "claude-fable-5-1",
}

// Claude calls the Messages API with the official SDK.
type Claude struct {
	Model string
	// BaseURL replaces the Claude API in tests.
	BaseURL string
}

// Generate implements Provider.
func (c Claude) Generate(ctx context.Context, r Request) (string, error) {
	// An empty key would let the SDK send no credential at all.
	if r.APIKey == "" {
		return "", KeyRejected
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.anthropic.com/"
	}
	// Only the user's key pays: the environment of the server is ignored. The
	// engine retries, so the SDK does not.
	client := anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithBaseURL(base),
		option.WithAPIKey(r.APIKey), option.WithHTTPClient(noRedirect), option.WithMaxRetries(0))
	params := anthropic.BetaMessageNewParams{
		Model:     c.Model,
		MaxTokens: maxClaudeTokens,
		System:    []anthropic.BetaTextBlockParam{{Text: r.Instructions}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(r.Input)),
		},
	}
	if slices.Contains(recentClaudeModels, c.Model) {
		params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	response, err := client.Beta.Messages.New(ctx, params)
	var refused *anthropic.Error
	if errors.As(err, &refused) && refused.StatusCode != http.StatusOK {
		return "", statusFailure(refused.StatusCode)
	}
	if err != nil {
		// The SDK's message is dropped: it can quote the response.
		if ctx.Err() != nil {
			return "", fmt.Errorf("%w: %w", Unavailable, ctx.Err())
		}
		return "", Unavailable
	}
	switch response.StopReason {
	case anthropic.BetaStopReasonEndTurn, anthropic.BetaStopReasonStopSequence:
	case anthropic.BetaStopReasonRefusal:
		return "", Refused
	case anthropic.BetaStopReasonMaxTokens:
		return "", Truncated
	default:
		return "", fmt.Errorf("%w: unfinished answer", Unavailable)
	}
	var answer strings.Builder
	for _, block := range response.Content {
		if text, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			answer.WriteString(text.Text)
		}
	}
	return answer.String(), nil
}
