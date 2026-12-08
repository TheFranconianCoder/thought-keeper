package usecases_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

// recentQueryStore serves the overview sidecar a recency answer reads. The other SourceStore
// methods are embedded and unused by the query.
type recentQueryStore struct {
	interfaces.SourceStore
	summaries map[string]string
}

func (s *recentQueryStore) OpenRendered(hash, suffix string) (io.ReadCloser, error) {
	text, ok := s.summaries[hash+suffix]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(strings.NewReader(text)), nil
}

func addRecentSource(t *testing.T, idx *fakeIndex, hash, title string, at time.Time) {
	t.Helper()
	if err := idx.UpsertSource(context.Background(), entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md", Path: hash + ".md",
		Title: title, ImportedAt: at,
		Steps: entities.StepSet{entities.StepDistill: {State: entities.StepOK}},
	}); err != nil {
		t.Fatalf("source: %v", err)
	}
}

// toolMessage is the answer the model saw after its last tool call: the tool role is what carries
// the data, and it is the only place a test can prove the tool returned the right thing.
func toolMessage(req interfaces.AgentRequest) string {
	last := ""
	for _, m := range req.Messages {
		if m.Role == "tool" {
			last = m.Content
		}
	}
	return last
}

func TestQueryRecentSourcesUsesTheOverview(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("a1", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "A recent article", fixedClock{}.Now().Add(-time.Hour))
	store := &recentQueryStore{summaries: map[string]string{
		hash + entities.SidecarSummary: "The article argues that caches need a versioned key.",
	}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"since":"24h"}`),
		finalResponse("In den letzten 24 Stunden ist eine Quelle hinzugekommen. [[source:" + hash + "|A recent article]]"),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx, Store: store,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}

	res, err := uc.Ask(ctx, ulid.Make(), "Fasse die jüngsten Sources der letzten 24h zusammen.")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !strings.Contains(res.Answer, "#/sources/"+hash) {
		t.Fatalf("answer = %q, want a source link", res.Answer)
	}
	if strings.Contains(res.Answer, "[[source:") {
		t.Fatalf("raw source citation survived: %q", res.Answer)
	}
	tool := toolMessage(gw.requests[1])
	if !strings.Contains(tool, "A recent article") || !strings.Contains(tool, "versioned key") {
		t.Fatalf("list_sources result = %q, want the title and the overview excerpt", tool)
	}
}

func TestQueryRecentSourcesEmptyWindow(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("b2", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "An old article", fixedClock{}.Now().Add(-48*time.Hour))
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"since":"24h"}`),
		finalResponse("In den letzten 24 Stunden ist keine Quelle hinzugekommen."),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}

	res, err := uc.Ask(ctx, ulid.Make(), "Fasse die jüngsten Sources der letzten 24h zusammen.")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[1])
	if !strings.Contains(tool, `"total":0`) {
		t.Fatalf("list_sources result = %q, want an empty window", tool)
	}
	if strings.Contains(tool, "An old article") {
		t.Fatalf("list_sources leaked a source outside the window: %q", tool)
	}
	if strings.Contains(res.Answer, "#/sources/") {
		t.Fatalf("an empty window was answered with a source: %q", res.Answer)
	}
}

func TestQueryRecentSourcesFallsBackToClaims(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("c3", 32)
	atomID := ulid.Make()
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "A source without an overview", fixedClock{}.Now().Add(-time.Hour))
	atoms := &fakeAtomRepo{saved: []entities.Atom{{
		ID: atomID, Topic: "caching", Claim: "A cache needs a versioned key.",
	}}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"since":"24h"}`),
		toolResponse("read_source_summary", `{"hash":"`+hash+`"}`),
		finalResponse("Die Quelle sagt, dass ein Cache einen versionierten Schlüssel braucht ([[claim:" + atomID.String() + "|A cache needs a versioned key.]])."),
	}}
	uc := usecases.Query{
		Atoms: atoms, Index: idx,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 5, Clock: fixedClock{},
	}

	res, err := uc.Ask(ctx, ulid.Make(), "Fasse die jüngsten Sources der letzten 24h zusammen.")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[2])
	if !strings.Contains(tool, `"available":false`) || !strings.Contains(tool, "A cache needs a versioned key.") {
		t.Fatalf("read_source_summary result = %q, want the claim fallback", tool)
	}
	if !strings.Contains(res.Answer, "#/claims/"+atomID.String()) {
		t.Fatalf("answer = %q, want the fallback claim cited", res.Answer)
	}
}

// TestQueryRecentSourcesPagesTheWholeWindow: twelve sources must not be silently reduced to the
// first eight. The tool reports next_offset, the model asks for the second page, and the answer can
// cover every source the window holds.
func TestQueryRecentSourcesPagesTheWholeWindow(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	now := fixedClock{}.Now()
	for i := 1; i <= 12; i++ {
		hash := fmt.Sprintf("%064x", i)
		addRecentSource(t, idx, hash, fmt.Sprintf("Source %02d", i), now.Add(-time.Duration(i)*time.Minute))
	}

	var answer strings.Builder
	answer.WriteString("Die 12 Quellen im Fenster:\n")
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&answer, "- Source %02d\n", i)
	}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"since":"24h"}`),
		toolResponse("list_sources", `{"since":"24h","offset":8}`),
		finalResponse(answer.String()),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 6, Clock: fixedClock{},
	}

	res, err := uc.Ask(ctx, ulid.Make(), "Fasse die jüngsten Sources der letzten 24h zusammen.")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	first := toolMessage(gw.requests[1])
	if !strings.Contains(first, `"next_offset":8`) || !strings.Contains(first, `"total":12`) {
		t.Fatalf("first page = %q, want 8 of 12 and a next offset", first)
	}
	second := toolMessage(gw.requests[2])
	if !strings.Contains(second, `"next_offset":0`) || !strings.Contains(second, `"total":12`) {
		t.Fatalf("second page = %q, want the last 4 and no next offset", second)
	}
	for i := 9; i <= 12; i++ {
		if !strings.Contains(second, fmt.Sprintf("Source %02d", i)) {
			t.Fatalf("second page = %q, want Source %02d", second, i)
		}
	}
	if got := strings.Count(res.Answer, "Source "); got != 12 {
		t.Fatalf("answer covers %d sources, want all 12: %q", got, res.Answer)
	}
}

func TestQueryListAtomsBySource(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("d4", 32)
	atomID := ulid.Make()
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "A source", fixedClock{}.Now())
	atoms := &fakeAtomRepo{saved: []entities.Atom{{
		ID: atomID, Topic: "caching", Claim: "A cache needs a versioned key.",
	}}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_atoms", `{"source":"`+hash+`"}`),
		finalResponse("The source says that a cache needs a versioned key."),
	}}
	uc := usecases.Query{
		Atoms: atoms, Index: idx,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}

	if _, err := uc.Ask(ctx, ulid.Make(), "What does the newest source say?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[1])
	if !strings.Contains(tool, atomID.String()) || !strings.Contains(tool, "A cache needs a versioned key.") {
		t.Fatalf("list_atoms result = %q, want the source's claim", tool)
	}
}

// markRecentChange makes an existing fake source a CHANGED page, which is what "updated" means.
func markRecentChange(idx *fakeIndex, hash string, at time.Time) {
	src := idx.m[hash]
	src.URLChanged = at
	idx.m[hash] = src
}

// TestQueryUpdatedSourcesMarksAndCounts: one window over one timestamp. A source that arrived is
// new, an older page whose body changed is updated, and the two counts add up to the total.
func TestQueryUpdatedSourcesMarksAndCounts(t *testing.T) {
	ctx := context.Background()
	now := fixedClock{}.Now()
	arrived := strings.Repeat("e1", 32)
	changed := strings.Repeat("e2", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, arrived, "A new arrival", now.Add(-time.Hour))
	addRecentSource(t, idx, changed, "An older page", now.Add(-72*time.Hour))
	markRecentChange(idx, changed, now.Add(-time.Hour))

	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"activity":"any","since":"24h"}`),
		finalResponse("Eine Quelle kam neu hinzu, eine ältere wurde aktualisiert."),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}
	if _, err := uc.Ask(ctx, ulid.Make(), "Was kam letzte Woche neu dazu oder wurde aktualisiert?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[1])
	for _, want := range []string{
		`"activity":"any"`, `"new_count":1`, `"updated_count":1`, `"total":2`,
		`"mark":"new"`, `"mark":"updated"`, `"changed_at"`,
	} {
		if !strings.Contains(tool, want) {
			t.Fatalf("list_sources result lacks %s: %q", want, tool)
		}
	}
	// The arrival carries no change time; only the updated row does.
	if strings.Count(tool, `"changed_at"`) != 1 {
		t.Fatalf("changed_at must appear once, on the updated row: %q", tool)
	}

	// Added mode reports zero updated sources, even though the vault has a changed page.
	gw2 := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"since":"24h"}`),
		finalResponse("Eine Quelle kam neu hinzu."),
	}}
	uc.Gateway = gw2
	if _, err := uc.Ask(ctx, ulid.Make(), "Was kam in den letzten 24 Stunden?"); err != nil {
		t.Fatalf("query added: %v", err)
	}
	addedTool := toolMessage(gw2.requests[1])
	if !strings.Contains(addedTool, `"activity":"added"`) || !strings.Contains(addedTool, `"updated_count":0`) {
		t.Fatalf("added result = %q, want activity added and no updated count", addedTool)
	}
	if strings.Contains(addedTool, "An older page") {
		t.Fatalf("added mode leaked an updated source: %q", addedTool)
	}
}

// TestQueryUpdatedSourceWithoutChangeRecord: the read is honest. A missing record answers
// record:false with the known change time; the tool never invents a difference.
func TestQueryUpdatedSourceWithoutChangeRecord(t *testing.T) {
	ctx := context.Background()
	now := fixedClock{}.Now()
	hash := strings.Repeat("f1", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "A changed page", now.Add(-72*time.Hour))
	markRecentChange(idx, hash, now.Add(-time.Hour))

	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"activity":"updated","since":"24h"}`),
		toolResponse("read_source_change", `{"hash":"`+hash+`"}`),
		finalResponse("Die Seite wurde aktualisiert; ein Änderungsprotokoll liegt nicht vor."),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx, Store: &recentQueryStore{},
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 5, Clock: fixedClock{},
	}
	if _, err := uc.Ask(ctx, ulid.Make(), "Was wurde letzte Woche aktualisiert?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[2])
	if !strings.Contains(tool, `"record":false`) || !strings.Contains(tool, `"changed_at"`) {
		t.Fatalf("read_source_change = %q, want record:false and the change time", tool)
	}
	if !strings.Contains(tool, "no change record") {
		t.Fatalf("read_source_change = %q, want an honest reason", tool)
	}
}

// TestQueryReadSourceChangeReturnsTheRecord: a stored change record is what the digest reads to say
// WHAT changed. The record is capped, and a cut record says so.
func TestQueryReadSourceChangeReturnsTheRecord(t *testing.T) {
	ctx := context.Background()
	now := fixedClock{}.Now()
	hash := strings.Repeat("f2", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, hash, "A changed page", now.Add(-72*time.Hour))
	markRecentChange(idx, hash, now.Add(-time.Hour))
	store := &recentQueryStore{summaries: map[string]string{
		hash + entities.SidecarChanges: "# Change at 2026-12-01T10:00:00Z\n\n+ A new paragraph.\n- An old one.\n",
	}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("list_sources", `{"activity":"updated","since":"24h"}`),
		toolResponse("read_source_change", `{"hash":"`+hash+`"}`),
		finalResponse("Die Seite hat einen neuen Absatz."),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx, Store: store,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 5, Clock: fixedClock{},
	}
	if _, err := uc.Ask(ctx, ulid.Make(), "Was wurde letzte Woche aktualisiert?"); err != nil {
		t.Fatalf("query: %v", err)
	}
	tool := toolMessage(gw.requests[2])
	if !strings.Contains(tool, `"record":true`) || !strings.Contains(tool, "+ A new paragraph.") {
		t.Fatalf("read_source_change = %q, want the change record", tool)
	}
}

// TestQueryScopedReadsItsSourceChangeRecord: a scoped question about what changed reads ITS OWN
// source, whatever hash the model names.
func TestQueryScopedReadsItsSourceChangeRecord(t *testing.T) {
	ctx := context.Background()
	now := fixedClock{}.Now()
	scope := strings.Repeat("f3", 32)
	other := strings.Repeat("f4", 32)
	idx := newFakeIndex()
	addRecentSource(t, idx, scope, "The open page", now.Add(-72*time.Hour))
	addRecentSource(t, idx, other, "Another page", now.Add(-72*time.Hour))
	markRecentChange(idx, scope, now.Add(-time.Hour))
	store := &recentQueryStore{summaries: map[string]string{
		scope + entities.SidecarChanges: "# Change\n\n+ The open page changed.\n",
	}}
	gw := &fakeGateway{responses: []interfaces.AgentResponse{
		toolResponse("read_source_change", `{"hash":"`+other+`"}`),
		finalResponse("Die offene Quelle hat sich geändert."),
	}}
	uc := usecases.Query{
		Atoms: &fakeAtomRepo{}, Index: idx, Store: store,
		Runs: &fakeRunRepo{}, Gateway: gw, Model: "test", MaxIterations: 4, Clock: fixedClock{},
	}
	if _, err := uc.AskScoped(ctx, ulid.Make(), "Was hat sich an dieser Quelle geändert?", scope); err != nil {
		t.Fatalf("scoped query: %v", err)
	}
	tool := toolMessage(gw.requests[1])
	if !strings.Contains(tool, "The open page changed.") || !strings.Contains(tool, scope) {
		t.Fatalf("scoped read = %q, want the scoped source's record", tool)
	}
	if strings.Contains(tool, other) {
		t.Fatalf("scoped read leaked another source: %q", tool)
	}
}
