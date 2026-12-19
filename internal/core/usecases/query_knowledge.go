package usecases

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	coremarkdown "github.com/TheFranconianCoder/thought-keeper/internal/core/markdown"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/agents"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

// Query is the use case of questions: the lexical search behind the search box, and the agent that
// answers a question over the claims, the wiki and the sources.
type Query struct {
	Atoms    interfaces.AtomRepository
	Clusters interfaces.ClusterRepository
	Lexical  interfaces.SearchRepository
	// Index answers the recency window (`list_sources`) and the source-tag fallback; Store reads a
	// source's overview sidecar (`read_source_summary`). Both are optional so a unit test can run
	// without a vault; the tools then report that the source side is not configured.
	Index interfaces.IndexRepository
	Store interfaces.SourceStore
	// Vocab reads the topic SHELF `list_topics` orients the agent on. Nil (a unit test, or a vault
	// without a vocabulary record) falls back to the observed catalog.
	Vocab interfaces.VocabularyStore
	// TopicShelf judges a shelf name by its share of all claims (vocabulary.shelf.max_share /
	// min_share): the orientation never shows a catch-all or a thin name.
	TopicShelf ShelfLimits
	// Asks persists every successful question/answer in the vault. Nil means no persistence (a
	// unit test or an embedding without a vault).
	Asks    interfaces.AskStore
	Runs    interfaces.RunRepository
	Gateway interfaces.AgentGateway
	Model   string
	// ReasoningEffort is how much the model may deliberate ('' for the endpoint's default).
	ReasoningEffort string
	MaxIterations   int
	// MaxToolResult and MaxHistoryChars bound one tool answer and the tool output carried across
	// the conversation. Ask raises both above the loop's default: a research session keeps more
	// evidence than a single lookup, and a page of search hits must fit in one answer.
	MaxToolResult   int
	MaxHistoryChars int
	Clock           interfaces.Clock
	Log             *slog.Logger
}

// QueryResult summarizes a query run.
type QueryResult struct {
	Answer      string
	Iterations  int
	TotalTokens int
	// Truncated says the run spent its research budget (turns or time) and the answer was taken
	// from what had been read. The answer is still usable; the run is marked so the reader can
	// tell it apart from a complete one.
	Truncated bool
}

// The recency window's bounds. One tool answer is capped by the loop (6 000 characters, 8 000 in
// Ask), so the list is PAGED: eight sources with a short overview excerpt per page, and the agent
// follows next_offset until the window is covered. A window too large for the transcript is grouped and
// named, never silently truncated; the model opens a full overview only when it needs it.
const (
	recentSourceLimit    = 8
	overviewExcerptChars = 400
	summaryReadChars     = 5000
	// changeRecordBytes is the most of a <hash>.changes.md record one tool answer carries. The
	// record is a cache of a write that already happened, not a stream: a whole page diff can be
	// huge, and the model needs enough to say WHAT changed, not the whole file.
	changeRecordBytes    = 4000
	claimFallbackLimit   = 20
	sourceClaimListLimit = 30

	// One search answer is a PAGE: eight hits with their claim and body fit one tool answer, so
	// the model reads evidence instead of the start of a truncated JSON array. It follows
	// next_offset only while the page does not cover what it is looking for.
	searchPageLimit = 8
	searchPageMax   = 20
	// searchFetchMax is the most hits the lexical search returns for one call. It also bounds how
	// far a search may be paged: past it the model refines the query instead of walking the tail
	// of a fuzzy match.
	searchFetchMax = 100

	// Ask keeps more of the transcript than the loop's default: a research session reads several
	// pages, and evidence that vanished after three answers cannot support the final one.
	askMaxToolResult   = 8000
	askMaxHistoryChars = 32000
	// askWrapUpReserve is the end of pipeline.run_timeout kept for the final answer. A turn that
	// starts inside the reserve is cut off by the run's own deadline, and a cut-off call has no
	// answer. Ninety seconds is several normal turns.
	askWrapUpReserve = 90 * time.Second
)

// AutomatedAsk is the provenance of a scheduled question: the rule, its current name and the
// absolute window this run covers. The name is used in the prompt only; the saved answer stores the
// slug, the window and no name.
type AutomatedAsk struct {
	Slug string
	Name string
	From time.Time
	To   time.Time
}

// Ask answers one question over the vault.
func (uc Query) Ask(ctx context.Context, runID ulid.ULID, question string) (QueryResult, error) {
	return uc.AskScoped(ctx, runID, question, "")
}

// AskScoped answers one question, restricted to a single source when scope is set.
func (uc Query) AskScoped(ctx context.Context, runID ulid.ULID, question, sourceHash string) (QueryResult, error) {
	return uc.ask(ctx, runID, question, sourceHash, nil)
}

// AskAutomated answers a scheduled question. It is an ordinary Ask with an absolute window appended
// to the system prompt and the rule's provenance written on the saved answer.
func (uc Query) AskAutomated(ctx context.Context, runID ulid.ULID, question, sourceHash string, automation AutomatedAsk) (QueryResult, error) {
	return uc.ask(ctx, runID, question, sourceHash, &automation)
}

// ask is the shared body of a person-asked and a scheduled question.
func (uc Query) ask(ctx context.Context, runID ulid.ULID, question, sourceHash string, automation *AutomatedAsk) (QueryResult, error) {
	scope := strings.TrimSpace(sourceHash)
	if scope != "" && !entities.IsSHA256Hex(scope) {
		return QueryResult{}, fmt.Errorf("query: invalid source hash %q", scope)
	}
	sourceName := scope
	if scope != "" && uc.Index != nil {
		src, err := uc.Index.GetSourceByHash(ctx, scope)
		if err != nil {
			return QueryResult{}, err
		}
		sourceName = sourceLabel(src)
	}
	scoped := scope != ""

	tools := []agents.Tool{
		{
			Def: interfaces.AgentToolDef{
				Name: "list_topics",
				Description: "List the claim TOPICS of the shelf: the bounded names the vault files claims under, " +
					"most used first, each with its claim count. The names the question itself resolves onto " +
					"come first and carry `matches_question`; the list is a head of the shelf, not the whole " +
					"catalog. Use it to learn which subjects the vault actually has.",
				Parameters: json.RawMessage(`{"type":"object","properties":{}}`),
			},
			Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
				digest, err := uc.topicDigest(ctx, question)
				if err != nil {
					return "", err
				}
				// The row count already bounds the head, but a shelf's names have no length bound: the
				// encoder is asked for each row and the array stops at the byte budget, so a vault of
				// long slugs can never hand the loop an array it would truncate mid-JSON.
				const digestBudget = 5000
				rows := make([]json.RawMessage, 0, len(digest))
				used := 2 // the brackets of the array
				for _, e := range digest {
					row := map[string]any{"topic": e.Topic, "claims": e.Claims}
					if e.Matched {
						row["matches_question"] = true
					}
					raw, marshalErr := json.Marshal(row)
					if marshalErr != nil {
						return "", marshalErr
					}
					if used+len(raw)+1 > digestBudget && len(rows) > 0 {
						break
					}
					used += len(raw) + 1
					rows = append(rows, raw)
				}
				out, marshalErr := json.Marshal(rows)
				if marshalErr != nil {
					return "", marshalErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name: "search",
				Description: "Search the CLAIMS. START HERE: one query with the question's key words. " +
					"The search is language-aware: it expands inflections and word families, and uses the " +
					"languages present in the vault. If the question's language differs from the vault, " +
					"also try the key terms in the vault's language. The hits come back with their full " +
					"claim and body. Short separate terms work best; symbols such as C++, C# and .NET are " +
					"supported. The answer is a PAGE: next_offset greater than zero means there are more " +
					"hits; call again with that offset when the page does not cover what you are looking " +
					"for. If a search returns nothing, retry with one or two distinctive terms instead of " +
					"repeating the same phrase.",
				Parameters: json.RawMessage(`{"type":"object","properties":{` +
					`"query":{"type":"string"},` +
					`"limit":{"type":"integer","description":"hits per page (default 8, at most 20)"},` +
					`"offset":{"type":"integer","description":"where the page starts (default 0)"}` +
					`},"required":["query"]}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Query  string `json:"query"`
					Limit  int    `json:"limit"`
					Offset int    `json:"offset"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = searchPageLimit
				}
				if limit > searchPageMax {
					limit = searchPageMax
				}
				offset := max(in.Offset, 0)
				// One hit beyond the page tells us whether a next page exists.
				want := min(offset+limit+1, searchFetchMax)
				hits, err := uc.searchForScope(ctx, in.Query, scope, want)
				if err != nil {
					return "", err
				}
				page := hits
				if offset >= len(page) {
					page = nil
				} else {
					page = page[offset:]
				}
				next := 0
				if len(page) > limit {
					page = page[:limit]
					next = offset + limit
				}
				m := make([]map[string]any, 0, len(page))
				for _, h := range page {
					hit := map[string]any{"id": h.ID, "kind": "claim"}
					if id, err := ulid.ParseStrict(h.ID); err == nil {
						if a, err := uc.Atoms.GetAtom(ctx, id); err == nil {
							hit["claim"] = a.Claim
							hit["body"] = a.Body
							hit["topic"] = a.Topic
							hit["type"] = string(a.Type)
							hit["status"] = string(a.Status)
						}
					}
					// A claim that could not be read keeps the FTS context; a readable one does not
					// spend bytes on a second copy of its text.
					if _, ok := hit["claim"]; !ok {
						hit["snippet"] = h.Snippet
					}
					m = append(m, hit)
				}
				out, marshalErr := json.Marshal(map[string]any{
					"query": in.Query, "offset": offset, "next_offset": next, "hits": m,
				})
				if marshalErr != nil {
					return "", marshalErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name:        "read_atom",
				Description: "Read one claim by id (claim, body, topic, type, status) together with its cluster peers: the claims it travels with.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				id, err := parseID(args)
				if err != nil {
					return "", err
				}
				a, err := uc.Atoms.GetAtom(ctx, id)
				if err != nil {
					return "", err
				}
				if scoped && !atomFromSource(a, scope) {
					return "", fmt.Errorf("claim %s does not belong to the selected source", a.ID)
				}
				res := map[string]any{
					"id": a.ID.String(), "claim": a.Claim, "body": a.Body, "topic": a.Topic,
					"type": string(a.Type), "status": string(a.Status),
				}
				// A scoped answer may not travel into another source's claims through a cluster peer.
				if !scoped {
					peerIDs := uc.clusterPeers(ctx, a.ID)
					peers := make([]map[string]string, 0, len(peerIDs))
					for _, pid := range peerIDs {
						if p, gErr := uc.Atoms.GetAtom(ctx, pid); gErr == nil {
							peers = append(peers, map[string]string{
								"id": p.ID.String(), "claim": p.Claim, "topic": p.Topic,
							})
						}
					}
					res["cluster_peers"] = peers
				}
				out, marshalErr := json.Marshal(res) //nolint:errcheck // a malformed value falls back to the zero value
				if marshalErr != nil {
					return "", marshalErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name: "list_atoms",
				Description: "List claims (id, topic, claim), optionally filtered by topic or by the hash " +
					"of the source they came from. Use `source` when a source has no overview yet and you " +
					"need its claims for a digest.",
				Parameters: json.RawMessage(`{"type":"object","properties":{"topic":{"type":"string"},"source":{"type":"string"}}}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Topic  string `json:"topic"`
					Source string `json:"source"`
				}
				// A malformed argument leaves the zero value: the tool then reports what it can find.
				_ = json.Unmarshal(args, &in) //nolint:errcheck // see above
				// A scoped question may list this source's claims, whatever the model asked for.
				if scoped {
					in.Source = scope
					in.Topic = ""
				}
				var (
					atoms []entities.Atom
					err   error
				)
				if hash := strings.TrimSpace(in.Source); hash != "" {
					if !entities.IsSHA256Hex(hash) {
						return "", fmt.Errorf("invalid source hash %q", hash)
					}
					atoms, err = uc.Atoms.ListAtomsBySource(ctx, hash)
					if len(atoms) > sourceClaimListLimit {
						atoms = atoms[:sourceClaimListLimit]
					}
				} else {
					atoms, err = uc.Atoms.ListAtoms(ctx, in.Topic, 50, 0)
				}
				if err != nil {
					return "", err
				}
				m := make([]map[string]string, 0, len(atoms))
				for _, a := range atoms {
					m = append(m, map[string]string{
						"id": a.ID.String(), "topic": a.Topic, "claim": a.Claim,
						"type": string(a.Type), "status": string(a.Status),
					})
				}
				out, marshalErr := json.Marshal(m)
				if marshalErr != nil {
					return "", marshalErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name: "list_sources",
				Description: "List the newest SOURCES in the vault, optionally within a time window. " +
					"START HERE for questions about what is new, recent, changed or \"the last 24 hours\" — " +
					"do not search claims first. `activity` chooses WHICH timestamp `since` bounds: " +
					"\"added\" (default) is when a source entered the vault, \"updated\" is when its stored " +
					"page body last materially changed, and \"any\" is either. A source that arrived inside " +
					"the window is NEW, never updated, even when its page also changed; only a URL page can " +
					"be updated. `since` accepts an RFC3339 timestamp or a duration back from now such as " +
					"24h, 7d or 168h; omit it for the newest sources without a window. Returns a page of " +
					"sources: hash, title, arrival time, mark (new or updated), kind, tags, claim count, " +
					"derivation state and a short excerpt of the overview, plus the window's total and its " +
					"new/updated counts. If `next_offset` is greater than 0, call the tool again with that " +
					"offset to read the rest of the window. Bookmarks and sitemap/feed containers are " +
					"counted but not listed: they have no overview. The window is never the publication date.",
				Parameters: json.RawMessage(`{"type":"object","properties":{` +
					`"activity":{"type":"string","description":"added (default), updated or any"},` +
					`"since":{"type":"string"},` +
					`"limit":{"type":"integer"},` +
					`"offset":{"type":"integer"}}}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Activity string `json:"activity"`
					Since    string `json:"since"`
					Limit    int    `json:"limit"`
					Offset   int    `json:"offset"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
				if uc.Index == nil {
					return "", fmt.Errorf("the source index is not configured")
				}
				activity, err := ParseSourceActivity(in.Activity)
				if err != nil {
					return "", err
				}
				since, err := ParseSince(in.Since, uc.Clock.Now())
				if err != nil {
					return "", err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = recentSourceLimit
				}
				if limit > recentSourceLimit {
					limit = recentSourceLimit
				}
				offset := max(in.Offset, 0)
				recent, err := uc.Index.ListRecentSources(ctx, activity, since, time.Time{}, limit, offset)
				if err != nil {
					return "", err
				}
				sources := make([]map[string]any, 0, len(recent.Sources))
				for _, src := range recent.Sources {
					state := src.Steps.State(entities.StepDistill)
					mark := recentSourceMark(src, activity, since)
					item := map[string]any{
						"hash":        src.Hash,
						"title":       sourceLabel(src),
						"kind":        string(src.Kind),
						"imported_at": src.ImportedAt.UTC().Format(time.RFC3339),
						"mark":        mark,
						"tags":        src.AllTags(),
						"atoms":       src.AtomCount,
						"distill":     string(state),
						"overview":    false,
					}
					// The change time is only meaningful on an updated row; an arrival carries no
					// change and must not look as if it had one.
					if mark == "updated" && !src.URLChanged.IsZero() {
						item["changed_at"] = src.URLChanged.UTC().Format(time.RFC3339)
					}
					// An overview is written after a COMPLETE distill. A stale or failed step can
					// leave an older summary behind; reading it would describe a text that is no
					// longer the source.
					if state == entities.StepOK && uc.Store != nil {
						if rc, oErr := uc.Store.OpenRendered(src.Hash, entities.SidecarSummary); oErr == nil {
							if text, rErr := readSummary(rc); rErr == nil && strings.TrimSpace(text) != "" {
								item["overview"] = true
								item["excerpt"] = Excerpt(text, overviewExcerptChars)
							}
						}
					}
					sources = append(sources, item)
				}
				nextOffset := 0
				if offset+len(recent.Sources) < recent.Total {
					nextOffset = offset + len(recent.Sources)
				}
				newCount, updatedCount := recent.Added, recent.Updated
				switch activity {
				case entities.SourceActivityAdded:
					updatedCount = 0
				case entities.SourceActivityUpdated:
					newCount = 0
				case entities.SourceActivityAny:
					// Without a lower bound every listed row is an arrival, so nothing is updated
					// and the two counts stay disjoint and add up to the total.
					if since.IsZero() {
						newCount = recent.Total
						updatedCount = 0
					}
				}
				res := map[string]any{
					"sources":       sources,
					"count":         len(sources),
					"activity":      sourceActivityLabel(activity),
					"total":         recent.Total,
					"new_count":     newCount,
					"updated_count": updatedCount,
					"offset":        offset,
					"next_offset":   nextOffset,
					"bookmarks":     recent.Bookmarks,
					"containers":    recent.Containers,
					"now":           uc.Clock.Now().UTC().Format(time.RFC3339),
				}
				if !since.IsZero() {
					res["since"] = since.UTC().Format(time.RFC3339)
				}
				out, mErr := json.Marshal(res)
				if mErr != nil {
					return "", mErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name: "read_source_summary",
				Description: "Read one source's overview in full, by hash. Use it for at most THREE " +
					"sources in a digest when the excerpt from list_sources is not enough. If no overview " +
					"has been written yet, it returns the source's claims instead (or the derivation " +
					"state while the source is still being processed).",
				Parameters: json.RawMessage(`{"type":"object","properties":{"hash":{"type":"string"}},"required":["hash"]}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Hash string `json:"hash"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
				if uc.Index == nil {
					return "", fmt.Errorf("the source index is not configured")
				}
				if scoped {
					in.Hash = scope
				}
				hash := strings.TrimSpace(in.Hash)
				if !entities.IsSHA256Hex(hash) {
					return "", fmt.Errorf("invalid source hash %q", hash)
				}
				src, err := uc.Index.GetSourceByHash(ctx, hash)
				if err != nil {
					return "", err
				}
				state := src.Steps.State(entities.StepDistill)
				res := map[string]any{
					"hash":        src.Hash,
					"title":       sourceLabel(src),
					"imported_at": src.ImportedAt.UTC().Format(time.RFC3339),
					"available":   false,
					"distill":     string(state),
				}
				if state == entities.StepOK && uc.Store != nil {
					if rc, oErr := uc.Store.OpenRendered(hash, entities.SidecarSummary); oErr == nil {
						if text, rErr := readSummary(rc); rErr == nil && strings.TrimSpace(text) != "" {
							res["available"] = true
							res["overview"] = Excerpt(text, summaryReadChars)
						}
					}
				}
				if available, _ := res["available"].(bool); !available {
					if state == entities.StepOK && uc.Atoms != nil {
						atoms, aErr := uc.Atoms.ListAtomsBySource(ctx, hash)
						if aErr == nil && len(atoms) > 0 {
							res["note"] = "No overview has been written yet; these are the source's claims."
							claims := make([]map[string]string, 0, claimFallbackLimit)
							for i, a := range atoms {
								if i >= claimFallbackLimit {
									break
								}
								claims = append(claims, map[string]string{
									"id": a.ID.String(), "topic": a.Topic, "claim": a.Claim,
								})
							}
							res["claims"] = claims
						} else if aErr == nil {
							res["note"] = "The source is derived but has no claims, so there is nothing to summarise."
						}
					} else if state != entities.StepOK {
						res["note"] = "This source is still being derived; its content is not ready to summarise."
					}
				}
				out, mErr := json.Marshal(res)
				if mErr != nil {
					return "", mErr
				}
				return string(out), nil
			},
		},
		{
			Def: interfaces.AgentToolDef{
				Name: "read_source_change",
				Description: "Read WHAT changed in one URL source, by hash. It returns the stored change " +
					"record of the page's last material body change (time, title before and after, a " +
					"diff of the readable body). Use it for at most THREE updated sources in a digest. " +
					"A source without a record answers record:false with the known change time — never " +
					"reconstruct a difference from the new text alone.",
				Parameters: json.RawMessage(`{"type":"object","properties":{"hash":{"type":"string"}},"required":["hash"]}`),
			},
			Run: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					Hash string `json:"hash"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
				if uc.Index == nil {
					return "", fmt.Errorf("the source index is not configured")
				}
				if scoped {
					in.Hash = scope
				}
				hash := strings.TrimSpace(in.Hash)
				if !entities.IsSHA256Hex(hash) {
					return "", fmt.Errorf("invalid source hash %q", hash)
				}
				src, err := uc.Index.GetSourceByHash(ctx, hash)
				if err != nil {
					return "", err
				}
				res := map[string]any{
					"hash":    src.Hash,
					"title":   sourceLabel(src),
					"record":  false,
					"changed": !src.URLChanged.IsZero(),
				}
				if !src.URLChanged.IsZero() {
					res["changed_at"] = src.URLChanged.UTC().Format(time.RFC3339)
				}
				if src.Kind != entities.SourceKindURL {
					res["reason"] = "only a URL page can change; this source is immutable after intake"
				} else if uc.Store == nil {
					res["reason"] = "the source store is not configured"
				} else if rc, oErr := uc.Store.OpenRendered(hash, entities.SidecarChanges); oErr == nil {
					text, truncated := readChangeRecord(rc)
					res["record"] = true
					res["truncated"] = truncated
					res["content"] = text
				} else {
					res["reason"] = "no change record is stored for this source"
				}
				out, mErr := json.Marshal(res)
				if mErr != nil {
					return "", mErr
				}
				return string(out), nil
			},
		},
	}

	// A scoped answer cannot survey the vault: the topic catalog and the recency list are
	// vault-wide tools, so they are not offered at all.
	if scoped {
		tools = slices.DeleteFunc(tools, func(t agents.Tool) bool {
			return t.Def.Name == "list_topics" || t.Def.Name == "list_sources"
		})
	}

	var languages []string
	if finder, ok := uc.Lexical.(interface {
		Languages(context.Context) ([]string, error)
	}); ok {
		if found, err := finder.Languages(ctx); err == nil {
			languages = found
		}
	}

	rec := NewStepRecorder(ctx, uc.Runs, runID, uc.Log)
	system := agents.QuerySystem
	if scoped {
		system = agents.QuerySourceSystem(sourceName, scope)
	}
	if automation != nil {
		system += "\n\n" + agents.AutomationWindowSystem(automation.Name, automation.Slug, automation.From, automation.To)
	}
	maxToolResult, maxHistory := uc.MaxToolResult, uc.MaxHistoryChars
	if maxToolResult <= 0 {
		maxToolResult = askMaxToolResult
	}
	if maxHistory <= 0 {
		maxHistory = askMaxHistoryChars
	}
	loop := agents.Loop{
		Gateway:         uc.Gateway,
		Model:           uc.Model,
		ReasoningEffort: uc.ReasoningEffort,
		System:          system,
		Tools:           tools,
		MaxIterations:   uc.MaxIterations,
		MaxToolResult:   maxToolResult,
		MaxHistoryChars: maxHistory,
		WrapUpReserve:   askWrapUpReserve,
		OnStep:          rec.OnStep,
		OnTurn:          turnLogger(uc.Log, "query"),
	}
	res, runErr := loop.Run(ctx, agents.QueryUser(question, languages, uc.Clock.Now()))

	run := entities.Run{
		ID: runID, Op: entities.RunQuery, Model: uc.Model,
		PromptTokens: res.Usage.PromptTokens, CompletionTokens: res.Usage.CompletionTokens,
		TotalTokens: res.Usage.TotalTokens, Iterations: res.Iterations, Truncated: res.Truncated,
		EndedAt: uc.Clock.Now(),
	}
	if runErr != nil { //nolint:errcheck // the run row is an audit trail; the work already ended
		run.Status = entities.RunFailed
		run.Error = runErr.Error()
		_ = uc.Runs.FinishRun(ctx, run) //nolint:errcheck // the run row is an audit trail; the work already ended
		return QueryResult{Iterations: res.Iterations, TotalTokens: res.Usage.TotalTokens, Truncated: res.Truncated}, runErr
	}
	if res.Truncated && uc.Log != nil {
		// The research budget was spent and the answer came from what was read. Worth saying: the
		// answer may be partial, and the next question can be narrower.
		uc.Log.Warn("query answered from what was read: the research budget was spent", "iterations", res.Iterations)
	}
	run.Status = entities.RunSucceeded
	// The saved file must already contain ordinary Markdown links; the [[claim:...]] and
	// [[source:...]] syntax is only the model's intermediate citation form. //nolint:errcheck // the run row is an audit trail; the work already ended
	answer := coremarkdown.NormalizeAskAnswer(res.Content)
	titleUsage := askTitleUsage{}
	if uc.Asks != nil {
		// The title is derived once from the finished answer. A failed title call never loses the
		// answer: the record is written without a title and the UI falls back to the question.
		titleUsage = deriveAskTitle(ctx, uc.Gateway, uc.Model, question, answer, uc.Log)
		run.PromptTokens += titleUsage.PromptTokens
		run.CompletionTokens += titleUsage.CompletionTokens
		run.TotalTokens += titleUsage.TotalTokens
	}
	run.Answer = answer
	_ = uc.Runs.FinishRun(ctx, run) //nolint:errcheck // the run row is an audit trail; the work already ended
	// EVERY successful Ask is saved; there is no separate "file" action any more. The run id is the
	// record's id, so the saved answer stays traceable to the run that produced it.
	if uc.Asks != nil {
		now := uc.Clock.Now()
		ask := entities.Ask{
			ID: runID, Title: titleUsage.Title, Question: question, Answer: answer,
			Tags:   AskTags(ctx, question, answer, uc.Atoms, uc.Index),
			Source: scope, Unread: true, CreatedAt: now, UpdatedAt: now,
		}
		if automation != nil {
			ask.Automation = &entities.AskAutomation{
				Slug: automation.Slug, From: automation.From, To: automation.To,
			}
		}
		if err := uc.Asks.Write(ctx, ask); err != nil && uc.Log != nil {
			uc.Log.Warn("ask: could not save the question/answer", "run", runID, "err", err)
		}
	}
	return QueryResult{
		Answer: answer, Iterations: res.Iterations,
		TotalTokens: res.Usage.TotalTokens + titleUsage.TotalTokens,
		Truncated:   res.Truncated,
	}, nil
}

// searchExcerpts is how many of a search's hits carry their text, and how much of it: enough to
// answer from, small enough that one tool result stays a tool result (the transcript is capped too).
const ()

// searchForScope searches claims, restricted to the source when one is selected. The index's
// scoped search is preferred; the fallback filters global hits by provenance, so even a repository
// without the scoped method cannot leak another source's claims.
func (uc Query) searchForScope(ctx context.Context, query, scope string, limit int) ([]interfaces.SearchHit, error) {
	if scope == "" {
		return uc.Lexical.Search(ctx, query, "atoms", limit)
	}
	if scoped, ok := uc.Lexical.(interface {
		SearchInSource(context.Context, string, string, int) ([]interfaces.SearchHit, error)
	}); ok {
		return scoped.SearchInSource(ctx, query, scope, limit)
	}
	hits, err := uc.Lexical.Search(ctx, query, "atoms", limit)
	if err != nil {
		return nil, err
	}
	out := make([]interfaces.SearchHit, 0, len(hits))
	for _, hit := range hits {
		if uc.Atoms == nil {
			continue
		}
		id, parseErr := ulid.ParseStrict(hit.ID)
		if parseErr != nil {
			continue
		}
		a, getErr := uc.Atoms.GetAtom(ctx, id)
		if getErr != nil {
			continue
		}
		if atomFromSource(a, scope) {
			out = append(out, hit)
		}
	}
	return out, nil
}

// atomFromSource says whether a claim carries provenance in this source.
func atomFromSource(a entities.Atom, hash string) bool {
	for _, src := range a.Sources {
		if src.Hash == hash {
			return true
		}
	}
	return false
}

// clusterPeers returns the other claims of the claim's clusters, bounded: the answer may use them as
// context, and the ids let the model read one in full if it needs the body.
func (uc Query) clusterPeers(ctx context.Context, id ulid.ULID) []ulid.ULID {
	if uc.Clusters == nil {
		return nil
	}
	clusters, err := uc.Clusters.ClusterIDsOfAtom(ctx, id)
	if err != nil {
		return nil
	}
	seen := map[ulid.ULID]bool{id: true}
	out := make([]ulid.ULID, 0, 8)
	for _, clusterID := range clusters {
		members, mErr := uc.Clusters.AtomsOfCluster(ctx, clusterID)
		if mErr != nil {
			continue
		}
		for _, member := range members {
			if seen[member] {
				continue
			}
			seen[member] = true
			out = append(out, member)
			if len(out) >= 8 {
				return out
			}
		}
	}
	return out
}

// sourceLabel is the name a reader sees for a source: the document's title, then the name it came
// in under, then a short hash. It is the same fallback the Sources lens uses; the model needs a
// name to link and never the raw address alone.
func sourceLabel(src entities.Source) string {
	if title := strings.TrimSpace(src.Title); title != "" {
		return title
	}
	if name := strings.TrimSpace(src.OriginalName); name != "" {
		return name
	}
	if len(src.Hash) > 12 {
		return src.Hash[:12]
	}
	return src.Hash
}

// recentSourceMark says which of the window's two halves a source is in. An arrival inside the
// window is NEW even when the page also changed, so the sets are disjoint and their counts add.
func recentSourceMark(src entities.Source, activity entities.SourceActivity, since time.Time) string {
	if activity == entities.SourceActivityAdded {
		return "new"
	}
	if activity == entities.SourceActivityUpdated {
		return "updated"
	}
	if since.IsZero() || !src.ImportedAt.Before(since) {
		return "new"
	}
	return "updated"
}

// sourceActivityLabel is the value the tool and its answer use for the mode. The zero value reads
// as "added", which is what it means.
func sourceActivityLabel(activity entities.SourceActivity) string {
	if activity == entities.SourceActivityAdded {
		return "added"
	}
	return string(activity)
}

// readChangeRecord reads at most changeRecordBytes of a change record on a UTF-8 rune boundary and
// says whether it was cut. A record cut mid-rune would carry a broken character into the answer.
func readChangeRecord(rc io.ReadCloser) (text string, truncated bool) {
	defer func() { _ = rc.Close() }() //nolint:errcheck // reading is done; a close error changes nothing
	body, err := io.ReadAll(io.LimitReader(rc, changeRecordBytes*4))
	if err != nil {
		return "", false
	}
	if len(body) <= changeRecordBytes {
		return string(body), false
	}
	cut := body[:changeRecordBytes]
	for len(cut) > 0 && !utf8.Valid(cut) {
		cut = cut[:len(cut)-1]
	}
	return string(cut) + "\n\n… (the change record was cut at " +
		strconv.Itoa(changeRecordBytes) + " bytes)", true
}

// readSummary reads an overview sidecar and closes it. The cap is a safety net against a corrupted
// file; a summary is prose, not a stream the answer keeps.
func readSummary(rc io.ReadCloser) (text string, err error) {
	defer func() {
		if cerr := rc.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	body, rErr := io.ReadAll(io.LimitReader(rc, 64<<10))
	return string(body), rErr
}

// Excerpt cuts a page's text to n characters at a word boundary, and says that it was cut.
func Excerpt(text string, n int) string {
	text = strings.TrimSpace(text)
	if len(text) <= n {
		return text
	}
	cut := text[:n]
	if i := strings.LastIndexAny(cut, " \n"); i > n/2 {
		cut = cut[:i]
	}
	return cut + " …"
}

func parseID(args json.RawMessage) (ulid.ULID, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ulid.ULID{}, err
	}
	id, err := ulid.ParseStrict(strings.TrimSpace(in.ID))
	if err != nil {
		return ulid.ULID{}, fmt.Errorf("invalid id %q", in.ID)
	}
	return id, nil
}
