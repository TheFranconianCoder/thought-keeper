package usecases

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

type titleGateway struct {
	content string
	err     error
	req     interfaces.AgentRequest
	calls   int
}

func (g *titleGateway) Complete(_ context.Context, req interfaces.AgentRequest) (interfaces.AgentResponse, error) {
	g.calls++
	g.req = req
	if g.err != nil {
		return interfaces.AgentResponse{}, g.err
	}
	return interfaces.AgentResponse{
		Message:          interfaces.AgentMessage{Role: "assistant", Content: g.content},
		PromptTokens:     3,
		CompletionTokens: 4,
		TotalTokens:      7,
	}, nil
}

func TestNormalizeAskTitle(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"Caching stores computed results", "Caching stores computed results"},
		{"## Caching stores computed results", "Caching stores computed results"},
		{"Title: **Caching stores computed results**.", "Caching stores computed results"},
		{"\n\n  \"Caching stores computed results\"  \nmore", "Caching stores computed results"},
		{"  Caching\nstores   results  ", "Caching"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := normalizeAskTitle(tt.raw); got != tt.want {
			t.Errorf("normalizeAskTitle(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestNormalizeAskTitleCapsAtAWordBoundary(t *testing.T) {
	long := strings.Repeat("word ", 40)
	got := normalizeAskTitle(long)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("title = %q, want a shortened title", got)
	}
	if n := len([]rune(got)); n > askTitleMax+1 {
		t.Fatalf("title has %d runes, want at most %d plus ellipsis", n, askTitleMax)
	}
}

func TestDeriveAskTitleUsesAnswerAndQuestionContext(t *testing.T) {
	gw := &titleGateway{content: `"Caching stores computed results".`}
	usage := deriveAskTitle(context.Background(), gw, "model", "What is caching?", "Caching stores a computed result.", nil)
	if usage.Title != "Caching stores computed results" || usage.TotalTokens != 7 {
		t.Fatalf("usage = %+v", usage)
	}
	if gw.calls != 1 {
		t.Fatalf("calls = %d, want one", gw.calls)
	}
	user := gw.req.Messages[len(gw.req.Messages)-1].Content
	if !strings.Contains(user, "What is caching?") || !strings.Contains(user, "Caching stores a computed result.") {
		t.Fatalf("user prompt = %q, want question context and answer", user)
	}
}

func TestDeriveAskTitleFallsBackToNoTitle(t *testing.T) {
	gw := &titleGateway{err: errors.New("no model")}
	usage := deriveAskTitle(context.Background(), gw, "model", "What is caching?", "Caching stores a result.", nil)
	if usage.Title != "" {
		t.Fatalf("title = %q, want empty fallback", usage.Title)
	}
	repeat := &titleGateway{content: "What is caching?"}
	if got := deriveAskTitle(context.Background(), repeat, "model", "What is caching?", "Caching stores a result.", nil); got.Title != "" {
		t.Fatalf("a title equal to the question = %q, want fallback", got.Title)
	}
}
