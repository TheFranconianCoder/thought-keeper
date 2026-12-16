package usecases

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/agents"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

const (
	askTitleTimeout = 20 * time.Second
	askTitleMax     = 120
)

// askTitleUsage is the derived title and the model tokens spent producing it. An empty title means
// the call failed or returned nothing usable; the answer is still saved and the UI falls back to
// the question.
type askTitleUsage struct {
	Title            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// deriveAskTitle asks the configured model for one short title of the answer. The question is
// passed only as context so references in the answer can be resolved. Failure is never an error of
// the Ask itself: it logs and returns no title.
func deriveAskTitle(ctx context.Context, gateway interfaces.AgentGateway, model, question, answer string, log *slog.Logger) askTitleUsage {
	if gateway == nil || strings.TrimSpace(model) == "" {
		return askTitleUsage{}
	}
	if strings.TrimSpace(question) == "" || strings.TrimSpace(answer) == "" {
		return askTitleUsage{}
	}
	callCtx, cancel := context.WithTimeout(ctx, askTitleTimeout)
	defer cancel()
	resp, err := gateway.Complete(callCtx, interfaces.AgentRequest{
		Model:           model,
		ReasoningEffort: "none",
		Messages: []interfaces.AgentMessage{
			{Role: "system", Content: agents.AskTitleSystem},
			{Role: "user", Content: agents.AskTitleUser(question, answer)},
		},
	})
	usage := askTitleUsage{
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
		TotalTokens:      resp.TotalTokens,
	}
	if err != nil {
		if log != nil {
			log.Warn("ask: the title could not be derived; falling back to the question", "err", err)
		}
		return usage
	}
	if resp.Truncated() {
		if log != nil {
			log.Warn("ask: the title hit the output limit; falling back to the question")
		}
		return usage
	}
	title := normalizeAskTitle(resp.Message.Content)
	if title == "" || strings.EqualFold(title, strings.TrimSpace(question)) {
		return usage
	}
	usage.Title = title
	return usage
}

// normalizeAskTitle turns the model's reply into one plain title line: no heading or emphasis
// markers, no wrapping quotes, no "Title:" label and no trailing period. A title longer than the
// cap is cut at a word boundary.
func normalizeAskTitle(raw string) string {
	line := ""
	for candidate := range strings.SplitSeq(raw, "\n") {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			line = trimmed
			break
		}
	}
	if line == "" {
		return ""
	}
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "title:") {
		line = strings.TrimSpace(line[len("title:"):])
	}
	line = strings.TrimSpace(strings.Trim(line, "*_`"))
	line = strings.TrimSpace(strings.Trim(line, "\"'“”„‘’"))
	line = strings.Join(strings.Fields(line), " ")
	line = strings.TrimRight(line, ".。")
	line = strings.TrimSpace(strings.Trim(line, "\"'“”„‘’*_`"))
	if line == "" {
		return ""
	}
	if utf8.RuneCountInString(line) > askTitleMax {
		runes := []rune(line)
		cut := askTitleMax
		for i := askTitleMax; i > 0; i-- {
			if runes[i-1] == ' ' {
				cut = i - 1
				break
			}
		}
		if cut <= 0 {
			cut = askTitleMax
		}
		line = strings.TrimSpace(string(runes[:cut])) + "…"
	}
	return line
}
