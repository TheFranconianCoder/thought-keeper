package usecases_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

type fakeSearch struct{ hits []interfaces.SearchHit }

func (f fakeSearch) Search(context.Context, string, string, int) ([]interfaces.SearchHit, error) {
	return f.hits, nil
}

func (f fakeSearch) SearchExact(context.Context, string, string, int) ([]interfaces.SearchHit, error) {
	return f.hits, nil
}

type fakeAskStore struct{ saved []entities.Ask }

func (f *fakeAskStore) Write(_ context.Context, a entities.Ask) error {
	f.saved = append(f.saved, a)
	return nil
}

func (f *fakeAskStore) Get(_ context.Context, id ulid.ULID) (entities.Ask, error) {
	for _, a := range f.saved {
		if a.ID == id {
			return a, nil
		}
	}
	return entities.Ask{}, nil
}

func (f *fakeAskStore) SetTitle(_ context.Context, id ulid.ULID, title string) (entities.Ask, error) {
	for i := range f.saved {
		if f.saved[i].ID != id {
			continue
		}
		if strings.TrimSpace(f.saved[i].Title) == "" {
			f.saved[i].Title = title
		}
		return f.saved[i], nil
	}
	return entities.Ask{}, nil
}

func (f *fakeAskStore) List(context.Context, int, int) ([]entities.Ask, error) { return f.saved, nil }
func (f *fakeAskStore) Delete(context.Context, ulid.ULID) error                { return nil }
func (f *fakeAskStore) Normalize(context.Context) (int, error)                 { return 0, nil }

func (f *fakeAskStore) CreatedSince(_ context.Context, since time.Time, limit int) (interfaces.AskBatch, error) {
	out := make([]entities.Ask, 0, len(f.saved))
	var oldest time.Time
	for _, a := range f.saved {
		if !a.CreatedAt.After(since) {
			continue
		}
		out = append(out, a)
		if oldest.IsZero() || a.CreatedAt.Before(oldest) {
			oldest = a.CreatedAt
		}
	}
	if limit > 0 && len(out) > limit {
		return interfaces.AskBatch{Count: len(out), Asks: out[:limit], Oldest: oldest}, nil
	}
	return interfaces.AskBatch{Count: len(out), Asks: out, Oldest: oldest}, nil
}

func (f *fakeAskStore) NewestCreated(context.Context) (time.Time, error) {
	var newest time.Time
	for _, a := range f.saved {
		if a.CreatedAt.After(newest) {
			newest = a.CreatedAt
		}
	}
	return newest, nil
}

func TestQueryAnswersWithCitations(t *testing.T) {
	ctx := context.Background()
	runRepo := &fakeRunRepo{}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{
			Message: interfaces.AgentMessage{Role: "assistant", ToolCalls: []interfaces.AgentToolCall{
				{ID: "c1", Name: "search", Arguments: `{"query":"caching"}`},
			}},
			TotalTokens: 50,
		},
		{
			Message:     interfaces.AgentMessage{Role: "assistant", Content: "Caching is subtle. See [[claim:01J8ZC5V9P0R7T2QK4W6Y8B3ND|Caching is subtle]].\n\nSources: [[claim:01J8ZC5V9P0R7T2QK4W6Y8B3ND|Caching is subtle]]"},
			TotalTokens: 20,
		},
	}}
	asks := &fakeAskStore{}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{},
		Lexical: fakeSearch{hits: []interfaces.SearchHit{
			{ID: ulid.Make().String(), Kind: "atom", Title: "Caching is subtle", Snippet: "s"},
		}},
		Asks: asks, Runs: runRepo, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}

	res, err := uc.Ask(ctx, ulid.Make(), "What about caching?")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !strings.Contains(res.Answer, "](#/claims/") || strings.Contains(res.Answer, "[[claim:") {
		t.Errorf("answer lacks a normalised citation: %q", res.Answer)
	}
	if runRepo.run.Status != entities.RunSucceeded || runRepo.run.Op != entities.RunQuery {
		t.Errorf("run = %+v", runRepo.run)
	}
	if len(runRepo.steps) != 1 || runRepo.steps[0].Tool != "search" {
		t.Errorf("steps = %+v", runRepo.steps)
	}
	if runRepo.run.TotalTokens != 70 {
		t.Errorf("tokens = %d, want 70", runRepo.run.TotalTokens)
	}
	if len(asks.saved) != 1 || asks.saved[0].Question != "What about caching?" {
		t.Errorf("saved asks = %+v, want the asked question", asks.saved)
	}
}

// TestScopedQueryStaysInOneSource: a question asked from a source may only use that source. The
// search is issued with the scope, the vault-wide tools are not offered, and the saved ask carries
// the source so "ask again" can stay scoped.
func TestScopedQueryStaysInOneSource(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("a", 64)
	runRepo := &fakeRunRepo{}
	search := &fakeScopedSearch{hits: []interfaces.SearchHit{
		{ID: ulid.Make().String(), Kind: "atom", Title: "A claim of the source", Snippet: "s"},
	}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{
			Message: interfaces.AgentMessage{Role: "assistant", ToolCalls: []interfaces.AgentToolCall{
				{ID: "c1", Name: "search", Arguments: `{"query":"claim"}`},
			}},
			TotalTokens: 40,
		},
		{
			Message:     interfaces.AgentMessage{Role: "assistant", Content: "The source says so."},
			TotalTokens: 10,
		},
	}}
	asks := &fakeAskStore{}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Lexical: search, Asks: asks, Runs: runRepo,
		Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}

	if _, err := uc.AskScoped(ctx, ulid.Make(), "What does this source say?", hash); err != nil {
		t.Fatalf("scoped query: %v", err)
	}
	if !search.scoped || search.scope != hash {
		t.Errorf("search scope = %q (called %v), want %q", search.scope, search.scoped, hash)
	}
	if len(asks.saved) != 1 || asks.saved[0].Source != hash {
		t.Errorf("saved asks = %+v, want the source on the ask", asks.saved)
	}
	if len(gw.requests) == 0 || !strings.Contains(gw.requests[0].Messages[0].Content, "ONE source") {
		t.Error("the scoped system prompt was not used")
	}
	for _, tool := range gw.requests[0].Tools {
		if tool.Name == "list_sources" || tool.Name == "list_topics" {
			t.Errorf("scoped query was offered the vault-wide tool %q", tool.Name)
		}
	}
}

// TestAutomatedQueryWritesTheWindowAndProvenance: a scheduled question appends the absolute window
// to the system prompt and records the rule and the window on the saved answer.
func TestAutomatedQueryWritesTheWindowAndProvenance(t *testing.T) {
	ctx := context.Background()
	from := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "Nothing new."}, TotalTokens: 5},
	}}
	asks := &fakeAskStore{}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Lexical: fakeSearch{}, Asks: asks, Runs: &fakeRunRepo{},
		Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}
	if _, err := uc.AskAutomated(ctx, ulid.Make(), "What is new?", "", usecases.AutomatedAsk{
		Slug: "morning-digest", Name: "Morning digest", From: from, To: to,
	}); err != nil {
		t.Fatalf("automated query: %v", err)
	}
	if len(gw.requests) == 0 || !strings.Contains(gw.requests[0].Messages[0].Content, "scheduled automation") {
		t.Fatal("the window paragraph was not appended to the system prompt")
	}
	system := gw.requests[0].Messages[0].Content
	if !strings.Contains(system, from.Format(time.RFC3339)) || !strings.Contains(system, to.Format(time.RFC3339)) {
		t.Fatalf("system prompt lacks the absolute window: %q", system)
	}
	if len(asks.saved) != 1 || asks.saved[0].Automation == nil {
		t.Fatalf("saved asks = %+v, want the provenance", asks.saved)
	}
	got := asks.saved[0].Automation
	if got.Slug != "morning-digest" || !got.From.Equal(from) || !got.To.Equal(to) {
		t.Fatalf("provenance = %+v, want slug and window", got)
	}
}

// TestQuerySpentBudgetIsRecorded: a run that spent its turns still answers, and the run says so.
// The flag is what keeps a partial answer from looking complete in the API.
func TestQuerySpentBudgetIsRecorded(t *testing.T) {
	runRepo := &fakeRunRepo{}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{
			Message: interfaces.AgentMessage{Role: "assistant", ToolCalls: []interfaces.AgentToolCall{
				{ID: "c1", Name: "search", Arguments: `{"query":"caching"}`},
			}},
			TotalTokens: 40,
		},
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "The claims I read say this."}, TotalTokens: 10},
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Lexical: fakeSearch{}, Asks: &fakeAskStore{}, Runs: runRepo,
		Gateway: gw, Model: "test", MaxIterations: 1, Clock: fixedClock{},
	}
	res, err := uc.Ask(context.Background(), ulid.Make(), "What about caching?")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !res.Truncated || !runRepo.run.Truncated {
		t.Errorf("truncated = %t (run %t), want both true after a spent budget", res.Truncated, runRepo.run.Truncated)
	}
	if res.Answer == "" || runRepo.run.Status != entities.RunSucceeded {
		t.Errorf("answer = %q, status = %q; want the partial answer on a succeeded run", res.Answer, runRepo.run.Status)
	}
}

// TestSearchAnswersOnePage: a search answer is one page with next_offset, so the model reads
// evidence instead of the beginning of a truncated JSON array. The offset names where the page
// starts; a hit beyond the page is what says there is a next one.
func TestSearchAnswersOnePage(t *testing.T) {
	hits := make([]interfaces.SearchHit, 5)
	for i := range hits {
		hits[i] = interfaces.SearchHit{ID: ulid.Make().String(), Kind: "atom", Title: "a claim", Snippet: "s"}
	}
	runRepo := &fakeRunRepo{}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{
			Message: interfaces.AgentMessage{Role: "assistant", ToolCalls: []interfaces.AgentToolCall{
				{ID: "c1", Name: "search", Arguments: `{"query":"caching","limit":2,"offset":2}`},
			}},
			TotalTokens: 40,
		},
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "Answer."}, TotalTokens: 10},
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Lexical: fakeSearch{hits: hits}, Asks: &fakeAskStore{},
		Runs: runRepo, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}
	if _, err := uc.Ask(context.Background(), ulid.Make(), "What about caching?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	var toolContent string
	for _, m := range gw.requests[1].Messages {
		if m.Role == "tool" {
			toolContent = m.Content
		}
	}
	var page struct {
		Offset     int              `json:"offset"`
		NextOffset int              `json:"next_offset"`
		Hits       []map[string]any `json:"hits"`
	}
	if err := json.Unmarshal([]byte(toolContent), &page); err != nil {
		t.Fatalf("search answer is not JSON: %v\n%s", err, toolContent)
	}
	if page.Offset != 2 || page.NextOffset != 4 || len(page.Hits) != 2 {
		t.Errorf("page = offset %d, next %d, hits %d; want 2, 4, 2", page.Offset, page.NextOffset, len(page.Hits))
	}
}

type fakeScopedSearch struct {
	fakeSearch
	scoped bool
	scope  string
}

func (f *fakeScopedSearch) SearchInSource(_ context.Context, _ string, source string, _ int) ([]interfaces.SearchHit, error) {
	f.scoped = true
	f.scope = source
	return f.hits, nil
}

// TestQueryStoresTheTitleDerivedFromTheAnswer: the title comes from the answer, is saved on the
// record, and its tokens are part of the run.
func TestQueryStoresTheTitleDerivedFromTheAnswer(t *testing.T) {
	ctx := context.Background()
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "Caching stores a computed result."}, TotalTokens: 10},
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "Caching stores computed results"}, TotalTokens: 5},
	}}
	asks := &fakeAskStore{}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Lexical: fakeSearch{}, Asks: asks, Runs: &fakeRunRepo{},
		Gateway: gw, Model: "test", MaxIterations: 2, Clock: fixedClock{},
	}
	if _, err := uc.Ask(ctx, ulid.Make(), "What is caching?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(asks.saved) != 1 || asks.saved[0].Title != "Caching stores computed results" {
		t.Fatalf("saved asks = %+v, want the derived title", asks.saved)
	}
	if len(gw.requests) != 2 {
		t.Fatalf("requests = %d, want answer plus title", len(gw.requests))
	}
	if !strings.Contains(gw.requests[1].Messages[0].Content, "title one saved answer") {
		t.Fatalf("title system prompt = %q", gw.requests[1].Messages[0].Content)
	}
}

// TestEnsureAskTitleBackfillsAnOlderAskOnce: an untitled answer gets its title on open, stays
// otherwise unchanged, and a second call does not ask the model again.
func TestEnsureAskTitleBackfillsAnOlderAskOnce(t *testing.T) {
	ctx := context.Background()
	id := ulid.Make()
	updated := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	store := &fakeAskStore{saved: []entities.Ask{{
		ID: id, Question: "What is caching?", Answer: "Caching stores a computed result.",
		UpdatedAt: updated, CreatedAt: updated,
	}}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		{Message: interfaces.AgentMessage{Role: "assistant", Content: "Caching stores computed results"}},
	}}
	uc := usecases.Asks{Store: store, Gateway: gw, Model: "test"}

	got, err := uc.EnsureTitle(ctx, id)
	if err != nil {
		t.Fatalf("ensure title: %v", err)
	}
	if got.Title != "Caching stores computed results" {
		t.Fatalf("title = %q", got.Title)
	}
	if !store.saved[0].UpdatedAt.Equal(updated) {
		t.Fatalf("updated_at moved to %v", store.saved[0].UpdatedAt)
	}
	if _, err := uc.EnsureTitle(ctx, id); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if len(gw.requests) != 1 {
		t.Fatalf("requests = %d, want the title generated once", len(gw.requests))
	}
}
