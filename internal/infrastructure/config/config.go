// Package config loads the YAML configuration with ${ENV} expansion and defaults.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the whole application configuration.
type Config struct {
	App      AppConfig      `yaml:"app"`
	Server   ServerConfig   `yaml:"server"`
	Vault    VaultConfig    `yaml:"vault"`
	Index    IndexConfig    `yaml:"index"`
	OpenAI   OpenAIConfig   `yaml:"openai"`
	Ask      AskConfig      `yaml:"ask"`
	Pipeline PipelineConfig `yaml:"pipeline"`
	// Vocabulary holds the targets of the three name vocabularies.
	Vocabulary VocabularyConfig `yaml:"vocabulary"`
	Cluster    ClusterConfig    `yaml:"cluster"`
	Capture    CaptureConfig    `yaml:"capture"`
	// Browser is the OPTIONAL local browser that renders a page before the converter reads it. It
	// is nil-free by construction: an absent binary means every page is read from the plain HTTP
	// response, exactly as before.
	Browser BrowserConfig `yaml:"browser"`
	// Assistant is the command assistant: how long its records live, how big a materialized set may
	// get, and how many rows one resolution may look at.
	Assistant AssistantConfig `yaml:"assistant"`
	Fetch     FetchConfig     `yaml:"fetch"`
	PDF       PDFConfig       `yaml:"pdf"`
	OCR       OCRConfig       `yaml:"ocr"`
	// Language holds the language of what the app WRITES: the interface's default, the claims the
	// distill step derives and the overviews the summary step writes. A source's own language is
	// detected per source and only tunes search; it never decides the output language.
	Language LanguageConfig `yaml:"language"`
}

// LanguageConfig is the content and interface language. Every value is an ISO 639-1 code (an ISO
// 639-3 code when no 639-1 exists); an empty value falls back to English. The UI language is only a
// DEFAULT: the PWA remembers the reader's own choice.
type LanguageConfig struct {
	UI      string `yaml:"ui"`
	Claims  string `yaml:"claims"`
	Summary string `yaml:"summary"`
}

type AppConfig struct {
	// Thought Keeper never launches a browser — you open the UI yourself (the
	// installed PWA, or the printed address). These are the desktop-shell options.
	Tray      bool `yaml:"tray"`
	Autostart bool `yaml:"autostart"`
	// SmartOpen makes the automatic open (tray "Open", the start-up open) prefer the INSTALLED PWA's
	// own launcher over the OS URL handler: the browser writes a launcher when it installs the app,
	// and starting that opens the app's own window (its icon, its window class) instead of a URL that
	// some handler has to place. Best-effort — when no launcher can be found the OS handler runs as
	// before. Off means: always the OS URL handler.
	SmartOpen bool `yaml:"smart_open"`
	// MemoryLimitMB is a SOFT ceiling on the Go heap (MiB); 0 means none. The association step
	// spikes the heap to read every claim and frees it again; without a ceiling the runtime returns
	// that memory to the OS only lazily, so the process can look big long after the work. A limit
	// makes the runtime collect sooner and give memory back on the way down — the knob for "the app
	// held 900 MB after a pass". Set it generously: below a pass's real working set it only buys GC
	// thrashing. It is a target, not a reservation: Go keeps the process below it where it can.
	MemoryLimitMB int `yaml:"memory_limit_mb"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
}

type VaultConfig struct {
	Root    string `yaml:"root"`
	Sources string `yaml:"sources"`
	Inbox   string `yaml:"inbox"`
	Atoms   string `yaml:"atoms"`
	// Wiki holds user-authored Markdown pages. A page is the truth; its source representation is
	// derived and lives under sources/ like every other source.
	Wiki     string `yaml:"wiki"`
	Clusters string `yaml:"clusters"`
	Asks     string `yaml:"asks"`
	// Commands holds the assistant's short-lived records: one utterance, the criteria it was
	// understood as, and the set it produced. They are pruned after `assistant.retention`, so the
	// directory is bounded by design.
	Commands string `yaml:"commands"`
	Trash    string `yaml:"trash"`
	// Vocabulary holds the canonical name vocabularies (topics, branches, tags) — the agent's
	// decisions about what a thing is CALLED, as opposed to what it says. A record, not a cache: a
	// reindex reads it, and it belongs in a versioned vault.
	Vocabulary string `yaml:"vocabulary"`
	// Interests holds the reader's standing rules: one Markdown file per interest. They are a
	// record like the vocabulary — a decision the index cannot rebuild — so they travel with the
	// vault and are never pruned.
	Interests string `yaml:"interests"`
	// Automations holds the reader's standing questions: one Markdown record per rule. Like an
	// interest it is a record the index cannot rebuild, so it travels with the vault.
	Automations string    `yaml:"automations"`
	Git         GitConfig `yaml:"git"`
}

type GitConfig struct {
	// IgnoreDerived keeps the DERIVED files out of a vault that is under version control: when the
	// vault is a git repository, the app makes sure .gitignore excludes them (append-only — a user's
	// own rules are never touched). On by default; turn it off to version the sidecars as well.
	IgnoreDerived bool `yaml:"ignore_derived"`
	// Enabled and CommitOnWrite are NOT implemented: the app never runs git. They are the shape of a
	// later feature (committing the vault on write), and they are documented as such so nobody
	// believes a setting does something it does not.
	Enabled       bool   `yaml:"enabled"`
	CommitOnWrite bool   `yaml:"commit_on_write"`
	Author        string `yaml:"author"`
}

type IndexConfig struct {
	// Path is the SQLite index. It sits in the VAULT ROOT: the index belongs to exactly one vault,
	// so moving or switching a vault takes it along — and it can be rebuilt from the vault's files
	// at any time (`reindex` + `rebuild-trees`).
	Path string `yaml:"path"`
	// Favicons is the one derived store that is NOT per source (two sources of one host share an
	// icon), so it lives in the vault's hidden cache directory.
	Favicons string `yaml:"favicons"`
}

type OpenAIConfig struct {
	BaseURL        string `yaml:"base_url"`
	BaseURLCompile string `yaml:"base_url_compile"`
	BaseURLReason  string `yaml:"base_url_reason"`
	APIKey         string `yaml:"api_key"`
	APIKeyCompile  string `yaml:"api_key_compile"`
	APIKeyReason   string `yaml:"api_key_reason"`
	ModelCompile   string `yaml:"model_compile"`
	// ReasoningEffortCompile keeps the cheap steps (distill, compile) from thinking for
	// thousands of tokens: those tokens are the wall-clock time. Empty = endpoint default.
	ReasoningEffortCompile string `yaml:"reasoning_effort_compile"`
	// ReasoningEffortDistill is separate on purpose: deciding what ONE claim is (distill) is the
	// only judgement call in the cheap phases — grouping and filing (compile) is mechanical. Empty
	// falls back to the compile value. Whether "low" earns its extra tokens is measurable: the
	// source log reports how many claims the AUDIT had to add afterwards, and what the parts cost.
	ReasoningEffortDistill string `yaml:"reasoning_effort_distill"`
	ReasoningEffortReason  string `yaml:"reasoning_effort_reason"`
	ModelReason            string `yaml:"model_reason"`
	// BlockedWindows are the UTC ranges ("HH:MM-HH:MM", start inclusive) in which the DERIVATION may
	// not call the model: the outline's naming, distill, the summary, the auto tags and the
	// vocabulary verbs. Ask and the assistant are interactive reads and stay allowed. A call still in
	// flight when a window opens is cut at the boundary; the work is kept and resumes afterwards.
	// Empty = no window at all. The default is the pair DeepSeek is used for: 01:00-04:00 and
	// 06:00-10:00 UTC.
	BlockedWindows []string `yaml:"blocked_windows"`
	MaxIterations  int      `yaml:"max_iterations"`
	// Retries and RetryBackoff make a slow endpoint transparent: a transient failure (timeout,
	// 429, 5xx) is retried with a doubling backoff instead of ending the run. A wrong key or a
	// bad request is not retried.
	Retries      int    `yaml:"retries"`
	RetryBackoff string `yaml:"retry_backoff"`
	Timeout      string `yaml:"timeout"`
	// MaxConcurrent caps the model calls that are in flight at once, across every operation. The
	// pipeline fans out over runs and parts (4 x 4 on the default), and an endpoint that rate-limits
	// turns that fan-out into a retry storm: one morning batch produced 2,497 retries and 1,004
	// failed turns. Zero means the default.
	MaxConcurrent int               `yaml:"max_concurrent"`
	Headers       map[string]string `yaml:"headers"`
}

// AskConfig is the research budget of one question. It is separate from openai.max_iterations
// because the two operations bound different work: a derivation asks for the claims of ONE small
// part (a couple of turns), while an answer may have to read several subjects and can reasonably
// spend many more turns. The derivation's own clamp (6-14 per part) is unchanged.
type AskConfig struct {
	// MaxIterations is how many model turns one Ask may take. Each turn may call several tools, so
	// this is a ceiling on the conversation, not on the number of searches. The run still ends with
	// an answer when it is spent: the loop takes one final turn without tools.
	MaxIterations int `yaml:"max_iterations"`
}

// PipelineConfig tunes the pipeline: the DOCUMENT steps (capture, outline, distill) run per source,
// the CLUSTER step runs over the whole vault while no document step runs. The knobs are grouped by
// that split.
type PipelineConfig struct {
	Auto        bool   `yaml:"auto"`
	AutoDistill bool   `yaml:"auto_distill"`
	Debounce    string `yaml:"debounce"`
	RunTimeout  string `yaml:"run_timeout"`
	// ClusterTimeout is the ceiling for one CLUSTER pass. The graph is built over the whole vault;
	// ten minutes cut it off before the association layer existed.
	ClusterTimeout string `yaml:"cluster_timeout"`
	// PartsPerRun bounds how many unclaimed PARTS (one text-bearing node each) one distill run
	// covers, so a large document is derived across several resumable runs.
	PartsPerRun int `yaml:"parts_per_run"`
	// AutoContinue queues the next run while a derivation is unfinished, so a book is
	// derived to the end without clicking again.
	AutoContinue bool `yaml:"auto_continue"`
	// ParallelRuns is how many document runs run at the same time — one per SOURCE (a source is never
	// derived twice at once). A source stuck against a slow endpoint must not hold up every other
	// document behind it.
	ParallelRuns int `yaml:"parallel_runs"`
	// ParallelQueries is how many Ask runs run at the same time. Ask is never gated, and one question
	// waiting for a slow model must not hold the next one: the reader can ask again while an answer
	// is still being written.
	ParallelQueries int `yaml:"parallel_queries"`
	// ParallelParts distills that many parts of a document at the same time. Parts are independent
	// (they only need the tree), so this divides a long document's wall-clock.
	ParallelParts int `yaml:"parallel_parts"`
	// AuditEvery turns the completeness audit into a sample: one part in N is read against its
	// claims after it was written. Zero or one audits every part.
	AuditEvery int `yaml:"audit_every"`
	// ReconcileInterval is how often the consistency job walks the vault: it checks that what the
	// step records say is on disk (a deleted outline invalidates everything after it), and it asks
	// the cluster step for a pass whenever there is something for it to do. Empty or "0" turns it off.
	ReconcileInterval string `yaml:"reconcile_interval"`
	// ReconcileBatch is how many sources one consistency pass looks at (the passes walk the vault in
	// slices, so a huge vault is checked over several ticks).
	ReconcileBatch int `yaml:"reconcile_batch"`
}

// VocabularyConfig holds the TARGETS of the name vocabularies. A vocabulary is a shelf: it has a
// size a reader can still navigate, and the derivation resolves every new name against it. A value
// of zero (or below) uses the default of 1,000 topics and 200 tags.
type VocabularyConfig struct {
	Topics     VocabularyNamespaceConfig `yaml:"topics"`
	SourceTags VocabularyNamespaceConfig `yaml:"source_tags"`
	WikiTags   VocabularyNamespaceConfig `yaml:"wiki_tags"`
	Coarsen    CoarsenConfig             `yaml:"coarsen"`
	Shelf      ShelfConfig               `yaml:"shelf"`
	Retopic    RetopicConfig             `yaml:"retopic"`
}

// ShelfConfig is the shelf's own maintenance. A shelf that could only be built once would be frozen on
// the day it was built: the corpus changes, and the vocabulary has to follow it.
type ShelfConfig struct {
	// RefitInterval is how often a SETTLED vocabulary re-synthesizes its shelf: a subject that earned
	// its mass takes a slot, a slot nobody uses gives its up. Empty = never (the shelf stays the record
	// it was built as). The claims an eviction removes from the shelf are re-derived by the retopic
	// pass, which is why a refit is safe to run: it moves a record, never a claim.
	RefitInterval string `yaml:"refit_interval"`
	// MaxShare is the largest share of ALL claims one topic may carry before it is a catch-all: a name
	// that means everything distinguishes nothing, so a refit neither promotes it nor keeps it on the
	// shelf. It is a share, not a count, so it scales with the corpus. Zero = the default.
	MaxShare float64 `yaml:"max_share"`
	// MinShare is the smallest share of all claims a shelf name may carry and keep its slot: below it a
	// topic is a thin singleton, and its slot is worth more to a subject the vault actually has. Zero =
	// the default.
	MinShare float64 `yaml:"min_share"`
}

// RetopicConfig is the per-claim repair: the claims whose topic the shelf could not take are asked
// about one batch at a time and every answer resolves onto the shelf. It is what actually reduces the
// topics to the shelf size — the coarsening can only file a name that means one thing.
type RetopicConfig struct {
	// Automatic is the self-driven pass. On by default: the reduction to the shelf is housekeeping.
	Automatic bool `yaml:"automatic"`
	// Budget bounds ONE automatic pass, like the coarsening's: the questions in flight are applied and
	// the gate goes back to the document steps.
	Budget string `yaml:"budget"`
}

// CoarsenConfig is the automatic coarsening: the pass that files a namespace's long tail onto its
// shelf. It is housekeeping, so it runs by itself — a vault that predates the shelf has tens of
// thousands of names outside it, and no reader should have to press a button for days.
type CoarsenConfig struct {
	// Automatic is the self-driven pass. On by default: the app asks for the next pass when the last
	// one ended, until the tail is settled or the shelf can no longer file it.
	Automatic bool `yaml:"automatic"`
	// Budget bounds ONE pass. The questions already in flight are applied before it returns; the next
	// pass continues from the watermark. It is what lets the exclusive gate go: a pass that holds it
	// for the whole run unit starves the document steps. Empty means no budget (the run's own ceiling
	// is the only bound), which is what a manual press uses.
	Budget string `yaml:"budget"`
}

// VocabularyNamespaceConfig is one namespace's ceiling.
type VocabularyNamespaceConfig struct {
	MaxNames int `yaml:"max_names"`
}

// CoarsenDuration is how long one coarsening pass may run before it stops asking. Zero means no
// budget: the run's own ceiling is the only bound.
func (c CoarsenConfig) CoarsenDuration() time.Duration { return budgetDuration(c.Budget) }

// RetopicDuration is how long one automatic retopic pass may run. Zero means no budget.
func (c RetopicConfig) RetopicDuration() time.Duration { return budgetDuration(c.Budget) }

// RefitDuration is how often a settled vocabulary re-synthesizes its shelf. Zero means never.
func (c ShelfConfig) RefitDuration() time.Duration { return budgetDuration(c.RefitInterval) }

func budgetDuration(raw string) time.Duration {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

type ClusterConfig struct {
	NeighborK          int     `yaml:"neighbor_k"`
	MinClaimScore      float64 `yaml:"min_claim_score"`
	MergeMinInternal   float64 `yaml:"merge_min_internal"`
	MergeMinGap        float64 `yaml:"merge_min_gap"`
	SplitMinCoreSize   int     `yaml:"split_min_core_size"`
	TopicSpanLimit     int     `yaml:"topic_span_limit"`
	MaxClusterClaims   int     `yaml:"max_cluster_claims"`
	AttachMinScore     float64 `yaml:"attach_min_score"`
	OverlapMinEdges    int     `yaml:"overlap_min_edges"`
	OverlapMax         int     `yaml:"overlap_max"`
	CrossTopicMinEdges int     `yaml:"cross_topic_min_edges"`
}

type CaptureConfig struct {
	DedupeByURL bool `yaml:"dedupe_by_url"`
	// RefreshInterval is the cadence at which ONE URL source (a page or a sitemap) may be revisited
	// (e.g. "168h" — once a week). The worker looks for due sources every hour; the interval itself
	// lives per source (url_checked_at), so a restart neither postpones nor doubles a refresh. Empty
	// disables the automatic refresh for pages and sitemaps (manual POST /api/v1/refresh-urls still
	// works). A blocked page is attempted again on the same cadence: it may become readable.
	RefreshInterval string `yaml:"refresh_interval"`
	// FeedRefreshInterval is the cadence for a FEED source (its item list), e.g. "24h". Feeds carry
	// new posts far more often than a page changes; empty disables the automatic feed refresh while
	// leaving pages and sitemaps on RefreshInterval.
	FeedRefreshInterval string `yaml:"feed_refresh_interval"`
	// RefreshMinGap paces the WHOLE update path: at most one source is taken in per gap — a due
	// check, a page a sitemap, feed or listing declared, a wiki page's link, a feed's own copy, an
	// inbox drop — and its fetch plus its document steps (capture, outline, distill, including a long
	// document's continuation runs) belong to that turn. The cadences above stay the minimum age of a
	// source; the gap is the throughput, and a sweep over N sources takes N × gap. A vault with more
	// pages than minutes per cadence needs more than one cadence to sweep, which is the price of being
	// polite (and of a small machine's CPU). Empty or "0s" is the old burst: every source at once.
	// The manual actions (POST /api/v1/refresh-urls, one source, a paste, a run, a reset) ignore it.
	RefreshMinGap string `yaml:"refresh_min_gap"`
	// ChangeMinWords is the materiality threshold of a page change. A change below the threshold does
	// not touch the stored snapshot (its bytes are the baseline the outline and the claims describe),
	// so the drift accumulates across checks; only a change of at least this many WORD POSITIONS
	// replaces the page, marks the source updated, writes the change record, moves its change time and
	// re-derives it. A ticking timestamp, a view counter or a typo therefore costs nothing. 0 turns the
	// rule off: every difference is a material change.
	ChangeMinWords int `yaml:"change_min_words"`
	// ChangeMinWordLength is the average length, in characters, the changed words must exceed: it is
	// what keeps "Updated 4 minutes ago" or "12 comments" from passing as prose. It only applies
	// while ChangeMinWords is above 0.
	ChangeMinWordLength int `yaml:"change_min_word_length"`
	// ChangeMinPercent is the SHARE of the stored page a change must be to count: at least this
	// percentage of the page's words must differ, on top of ChangeMinWords. It is what keeps a long
	// page from being re-derived for one gained sentence while a short one is still governed by the
	// floor. 0 turns off only the share rule.
	ChangeMinPercent int `yaml:"change_min_percent"`
	// MinTextChars: a fetched page with less extracted text than this is kept as a
	// bookmark (metadata only, never distilled) instead of an indexed document.
	MinTextChars int `yaml:"min_text_chars"`
	// ListingMaxPages bounds the INITIAL walk of a listing's pagination (a blog index, a newsletter
	// archive). A listing is captured by following every page it declares up to this many; a refresh
	// only reads page 1, because new articles appear there first. Default 100.
	ListingMaxPages int `yaml:"listing_max_pages"`
}

// AssistantConfig is the command assistant. A command is a short-lived record: the retention is
// what keeps the history small, and the set is bounded because a command is a UI state, not an
// export.
type AssistantConfig struct {
	// Retention is how long a command lives, e.g. "168h" (one week). Emptied, the history is kept
	// forever — and every address it ever handed out keeps working.
	Retention string `yaml:"retention"`
	// PruneInterval is how often the retention is ENFORCED, e.g. "24h". It is not a cadence that
	// needs to be fine: a command that lives an hour longer costs nothing, and the pass walks the
	// whole commands/ directory. Empty disables the automatic pass (the files stay).
	PruneInterval string `yaml:"prune_interval"`
	// MaxItems bounds the materialized set of one command. The banner says when it was cut.
	MaxItems int `yaml:"max_items"`
	// ScanLimit bounds how many rows one resolution looks at. Criteria the index cannot express (a
	// time window, a derivation state) are applied over that window, and the record says so.
	ScanLimit int `yaml:"scan_limit"`
}

type FetchConfig struct {
	Timeout      string `yaml:"timeout"`
	MaxBytes     int64  `yaml:"max_bytes"`
	UserAgent    string `yaml:"user_agent"`
	AllowPrivate bool   `yaml:"allow_private"`
}

// BrowserConfig is the local rendering engine. There is exactly one engine (Lightpanda); the
// section exists so its binary, its patience and its honesty are configurable, not because the
// engine is pluggable.
type BrowserConfig struct {
	// Path is the binary. Empty means "lightpanda from PATH". A missing binary is not an error:
	// the app reports it in Status and reads pages from the plain HTTP response.
	Path string `yaml:"path"`
	// Timeout is the ceiling for one rendered page: navigation, scripts and the dump.
	Timeout string `yaml:"timeout"`
	// Wait is how long a page may take after it loaded before the DOM is dumped.
	Wait string `yaml:"wait"`
	// WaitUntil is the event the dump waits for: `load` stops at the shell of a single-page app,
	// `networkidle` (the default) waits for the data its scripts fetched, `done` for full quiescence
	// (a page with constant background activity runs to `wait` instead).
	WaitUntil string `yaml:"wait_until"`
	// LoadStylesheets fetches CSS, so content hidden by a stylesheet is hidden in the DOM too. It
	// costs requests; images, iframes and workers stay off.
	LoadStylesheets bool `yaml:"load_stylesheets"`
	// ObeyRobots lets the browser honour the site's robots.txt. Off by default: the reader asked
	// for ONE page, and the app never crawls on its own.
	ObeyRobots bool `yaml:"obey_robots"`
}

type PDFConfig struct {
	TextTool string `yaml:"text_tool"`
	MaxBytes int64  `yaml:"max_bytes"`
	MaxPages int    `yaml:"max_pages"`
}

type OCRConfig struct {
	Enabled             bool     `yaml:"enabled"`
	Rasterizer          string   `yaml:"rasterizer"`
	Tesseract           string   `yaml:"tesseract"`
	Languages           []string `yaml:"languages"`
	DPI                 int      `yaml:"dpi"`
	MinTextCharsPerPage int      `yaml:"min_text_chars_per_page"`
	MaxPages            int      `yaml:"max_pages"`
	Timeout             string   `yaml:"timeout"`
}

// Defaults returns a fully populated configuration with sensible defaults.
func Defaults() Config {
	return Config{
		App:    AppConfig{Tray: true, Autostart: false, SmartOpen: true},
		Server: ServerConfig{Addr: "127.0.0.1:9210"},
		Vault: VaultConfig{
			Root:       "~/thought-keeper",
			Sources:    "sources",
			Inbox:      "inbox",
			Atoms:      "atoms",
			Wiki:       "wiki",
			Clusters:   "clusters",
			Asks:       "asks",
			Commands:   "commands",
			Trash:      ".trash",
			Vocabulary: "vocabulary",
			Git:        GitConfig{IgnoreDerived: true, CommitOnWrite: true, Author: "thought-keeper <agent@localhost>"},
		},
		Index: IndexConfig{Path: defaultIndexPath, Favicons: defaultFaviconsPath},
		OpenAI: OpenAIConfig{
			ModelCompile: "gpt-4o-mini",
			ModelReason:  "gpt-4o",
			// The derivation keeps these hours: DeepSeek is the endpoint this app is run against, and
			// these are its expensive windows. A call that is running when one opens is cut at the
			// boundary; the work resumes when it closes. An empty list turns the rule off.
			BlockedWindows: []string{"01:00-04:00", "06:00-10:00"},
			// Minimal everywhere: this is mechanical work (grouping, filing, looking up).
			ReasoningEffortCompile: "minimal",
			ReasoningEffortDistill: "minimal",
			ReasoningEffortReason:  "minimal",
			MaxIterations:          16,
			// A compile turn with many atoms needs room; a timeout is retried, but a bigger
			// ceiling keeps it from happening in the first place.
			// A retry ladder on top of a 120 s ceiling is at most ~6 minutes for one call — bounded
			// by the run's own run_timeout, and never a silent twenty-minute hang.
			Retries:      2,
			RetryBackoff: "2s",
			// The design doc has always said 300 s: one call may be a whole-catalog vocabulary question
			// or a compile turn over a batch of claims, and 120 s cut both of them off. A timeout is
			// retried, so the ceiling is patience, not a budget.
			Timeout: "300s",
			// Six calls in flight is already a fast batch; sixteen was enough to be rate-limited
			// into re-deriving a third of the work.
			MaxConcurrent: 6,
		},
		// A question is research, not a lookup: a multi-part question spends several turns per
		// subject. The derivation keeps openai.max_iterations (16), clamped to 6-14 per part.
		Ask: AskConfig{MaxIterations: 32},
		Pipeline: PipelineConfig{
			Auto: true, AutoDistill: true, Debounce: "3s", RunTimeout: "10m", ClusterTimeout: "30m",
			PartsPerRun: 12, AutoContinue: true, ParallelParts: 4, ParallelRuns: 4, ParallelQueries: 3,
			AuditEvery:        4,
			ReconcileInterval: "1m", ReconcileBatch: 500,
		},
		Vocabulary: VocabularyConfig{
			// A shelf of 1,000 claim topics and 200 source tags is navigable and still specific.
			// The measured vault grew to 57,181 topics because nothing bounded it, and its share band
			// (ADR 0009) only filled ~700 of a 3,000 target, so the ceiling never bound (ADR 0010).
			Topics:     VocabularyNamespaceConfig{MaxNames: 1000},
			SourceTags: VocabularyNamespaceConfig{MaxNames: 200},
			WikiTags:   VocabularyNamespaceConfig{MaxNames: 200},
			// The coarsening runs by itself and hands the gate back every quarter of an hour: the
			// gate is what the document steps wait on, and a migration of hours must not own it.
			Coarsen: CoarsenConfig{Automatic: true, Budget: "15m"},
			// A settled shelf follows the corpus once a day; the repair pass runs like the coarsening.
			Shelf:   ShelfConfig{RefitInterval: "24h", MaxShare: 0.02, MinShare: 0.0001},
			Retopic: RetopicConfig{Automatic: true, Budget: "15m"},
		},
		Cluster: ClusterConfig{
			NeighborK: 16, MinClaimScore: 0.05, MergeMinInternal: 0.22, MergeMinGap: 0.04,
			SplitMinCoreSize: 3, TopicSpanLimit: 12, MaxClusterClaims: 80,
			AttachMinScore: 0.18, OverlapMinEdges: 4, OverlapMax: 2, CrossTopicMinEdges: 3,
		},
		Capture: CaptureConfig{
			DedupeByURL: true, RefreshInterval: "168h", FeedRefreshInterval: "24h",
			RefreshMinGap: "1m", MinTextChars: 400, ListingMaxPages: 100,
			ChangeMinWords: 40, ChangeMinWordLength: 5, ChangeMinPercent: 1,
		},
		Assistant: AssistantConfig{
			// A week is long enough to find yesterday's request again, and short enough that the
			// history never becomes a second vault.
			Retention: "168h", PruneInterval: "24h", MaxItems: 2000, ScanLimit: 1000,
		},
		Fetch: FetchConfig{
			Timeout:   "20s",
			MaxBytes:  5 << 20,
			UserAgent: "thought-keeper/0.1 (+local)",
		},
		Browser: BrowserConfig{
			Timeout: "30s", Wait: "5s", WaitUntil: "networkidle", LoadStylesheets: true,
		},
		PDF: PDFConfig{TextTool: "pdftotext", MaxBytes: 50 << 20, MaxPages: 2000},
		OCR: OCRConfig{
			Enabled:             true,
			Rasterizer:          "pdftocairo",
			Tesseract:           "tesseract",
			Languages:           []string{"eng"},
			DPI:                 300,
			MinTextCharsPerPage: 32,
			MaxPages:            500,
			Timeout:             "5m",
		},
		Language: LanguageConfig{UI: "en", Claims: "en", Summary: "en"},
	}
}

// Load reads the config from path. An empty path uses the default location. A
// missing file is not an error — defaults are used. ${ENV} references are expanded
// and a leading ~ is resolved to the home directory.
func Load(path string) (Config, error) {
	loaded, err := LoadFull(path)
	return loaded.Config, err
}

// LoadFull is Load with the provenance the Config overlay needs: the resolved path, whether the file
// exists, which keys the FILE declared, which keys the VAULT file declared, and which keys the
// ENVIRONMENT decided (with the variable that decided them). The values are exactly what Load
// returns — Load is a wrapper around this.
//
// The effective configuration is the machine file over the defaults, then the vault's own
// vault.yaml over that. A vault key the vault file declares wins over the machine; a key it leaves
// out falls back to the machine, so an existing install without vault.yaml keeps working.
func LoadFull(path string) (Loaded, error) {
	if path == "" {
		path = DefaultPath()
	}
	resolved := expandHome(path)
	data, readErr := os.ReadFile(resolved)
	exists := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		cfg := Defaults()
		env := applyDefaults(&cfg)
		return Loaded{Config: cfg, Path: resolved, Env: env, VaultPath: VaultPath(cfg)},
			fmt.Errorf("read config: %w", readErr)
	}
	text := ""
	if exists {
		text = os.ExpandEnv(string(data))
	}
	cfg, err := machineConfig(data)
	if err != nil {
		env := applyDefaults(&cfg)
		return Loaded{Config: cfg, Path: resolved, Exists: exists, Env: env, VaultPath: VaultPath(cfg)},
			fmt.Errorf("parse config: %w", err)
	}
	vaultPath := VaultPath(cfg)
	vaultData, vaultErr := os.ReadFile(vaultPath)
	vaultExists := vaultErr == nil
	if vaultErr != nil && !os.IsNotExist(vaultErr) {
		env := applyDefaults(&cfg)
		return Loaded{
			Config: cfg, Path: resolved, Exists: exists, Set: declaredKeys(text),
			Env: env, VaultPath: vaultPath,
		}, fmt.Errorf("read vault config: %w", vaultErr)
	}
	vaultSet := map[string]bool{}
	if vaultExists {
		merged := cfg
		vaultSet, err = mergeVault(&merged, vaultData)
		if err != nil {
			// The overlay still shows the running values; the file is what is broken.
			env := applyDefaults(&cfg)
			return Loaded{
				Config: cfg, Path: resolved, Exists: exists, Set: declaredKeys(text),
				Env: env, VaultPath: vaultPath, VaultExists: true,
			}, err
		}
		cfg = merged
	}
	env := applyDefaults(&cfg)
	return Loaded{
		Config:      cfg,
		Path:        resolved,
		Exists:      exists,
		Set:         declaredKeys(text),
		Env:         env,
		VaultPath:   vaultPath,
		VaultExists: vaultExists,
		VaultSet:    vaultSet,
	}, nil
}

// applyDefaults fills empty fields that the YAML left zeroed. The returned map names the dotted keys
// the ENVIRONMENT decided, with the variable that decided each one, so a reader can be told that a
// value in the overlay is not the file's to change.
func applyDefaults(c *Config) map[string]string {
	env := map[string]string{}
	d := Defaults()
	if c.Server.Addr == "" {
		c.Server.Addr = d.Server.Addr
	}
	if c.Vault.Root == "" {
		c.Vault.Root = d.Vault.Root
	}
	if c.Vault.Sources == "" {
		c.Vault.Sources = d.Vault.Sources
	}
	if c.Vault.Inbox == "" {
		c.Vault.Inbox = d.Vault.Inbox
	}
	if c.Vault.Atoms == "" {
		c.Vault.Atoms = d.Vault.Atoms
	}
	if c.Vault.Wiki == "" {
		c.Vault.Wiki = d.Vault.Wiki
	}
	if c.Vault.Clusters == "" {
		c.Vault.Clusters = d.Vault.Clusters
	}
	if c.Vault.Trash == "" {
		c.Vault.Trash = d.Vault.Trash
	}
	if c.Index.Path == "" {
		c.Index.Path = d.Index.Path
	}
	if c.OpenAI.BaseURL == "" {
		c.OpenAI.BaseURL = d.OpenAI.BaseURL
	}
	if c.OpenAI.Timeout == "" {
		c.OpenAI.Timeout = d.OpenAI.Timeout
	}
	if c.OpenAI.Retries == 0 {
		c.OpenAI.Retries = d.OpenAI.Retries
	}
	if c.OpenAI.RetryBackoff == "" {
		c.OpenAI.RetryBackoff = d.OpenAI.RetryBackoff
	}
	if c.OpenAI.MaxConcurrent <= 0 {
		c.OpenAI.MaxConcurrent = d.OpenAI.MaxConcurrent
	}
	if c.Ask.MaxIterations <= 0 {
		c.Ask.MaxIterations = d.Ask.MaxIterations
	}
	if c.Pipeline.AuditEvery <= 0 {
		c.Pipeline.AuditEvery = d.Pipeline.AuditEvery
	}
	if c.Vocabulary.Topics.MaxNames <= 0 {
		c.Vocabulary.Topics.MaxNames = d.Vocabulary.Topics.MaxNames
	}
	if c.Vocabulary.SourceTags.MaxNames <= 0 {
		c.Vocabulary.SourceTags.MaxNames = d.Vocabulary.SourceTags.MaxNames
	}
	if c.Vocabulary.WikiTags.MaxNames <= 0 {
		c.Vocabulary.WikiTags.MaxNames = d.Vocabulary.WikiTags.MaxNames
	}
	if c.Vocabulary.Coarsen.Budget == "" {
		c.Vocabulary.Coarsen.Budget = d.Vocabulary.Coarsen.Budget
	}
	if c.Vocabulary.Retopic.Budget == "" {
		c.Vocabulary.Retopic.Budget = d.Vocabulary.Retopic.Budget
	}
	if c.Vocabulary.Shelf.RefitInterval == "" {
		c.Vocabulary.Shelf.RefitInterval = d.Vocabulary.Shelf.RefitInterval
	}
	if c.Vocabulary.Shelf.MaxShare <= 0 {
		c.Vocabulary.Shelf.MaxShare = d.Vocabulary.Shelf.MaxShare
	}
	if c.Vocabulary.Shelf.MinShare <= 0 {
		c.Vocabulary.Shelf.MinShare = d.Vocabulary.Shelf.MinShare
	}
	if c.Pipeline.PartsPerRun <= 0 {
		c.Pipeline.PartsPerRun = d.Pipeline.PartsPerRun
	}
	if c.Pipeline.ReconcileBatch <= 0 {
		c.Pipeline.ReconcileBatch = d.Pipeline.ReconcileBatch
	}
	if c.Capture.ListingMaxPages <= 0 {
		c.Capture.ListingMaxPages = d.Capture.ListingMaxPages
	}
	if c.Pipeline.ParallelRuns <= 0 {
		c.Pipeline.ParallelRuns = d.Pipeline.ParallelRuns
	}
	if c.Pipeline.ParallelQueries <= 0 {
		c.Pipeline.ParallelQueries = d.Pipeline.ParallelQueries
	}
	if c.Pipeline.ParallelParts <= 0 {
		c.Pipeline.ParallelParts = d.Pipeline.ParallelParts
	}
	if c.Pipeline.RunTimeout == "" {
		c.Pipeline.RunTimeout = d.Pipeline.RunTimeout
	}
	if c.Pipeline.ClusterTimeout == "" {
		c.Pipeline.ClusterTimeout = d.Pipeline.ClusterTimeout
	}
	if c.Cluster.NeighborK <= 0 {
		c.Cluster.NeighborK = d.Cluster.NeighborK
	}
	if c.Cluster.MinClaimScore <= 0 {
		c.Cluster.MinClaimScore = d.Cluster.MinClaimScore
	}
	if c.Cluster.MergeMinInternal <= 0 {
		c.Cluster.MergeMinInternal = d.Cluster.MergeMinInternal
	}
	if c.Cluster.MergeMinGap <= 0 {
		c.Cluster.MergeMinGap = d.Cluster.MergeMinGap
	}
	if c.Cluster.SplitMinCoreSize <= 0 {
		c.Cluster.SplitMinCoreSize = d.Cluster.SplitMinCoreSize
	}
	if c.Cluster.TopicSpanLimit <= 0 {
		c.Cluster.TopicSpanLimit = d.Cluster.TopicSpanLimit
	}
	if c.Cluster.MaxClusterClaims <= 0 {
		c.Cluster.MaxClusterClaims = d.Cluster.MaxClusterClaims
	}
	if c.Cluster.AttachMinScore <= 0 {
		c.Cluster.AttachMinScore = d.Cluster.AttachMinScore
	}
	if c.Cluster.OverlapMinEdges <= 0 {
		c.Cluster.OverlapMinEdges = d.Cluster.OverlapMinEdges
	}
	if c.Cluster.OverlapMax <= 0 {
		c.Cluster.OverlapMax = d.Cluster.OverlapMax
	}
	if c.Cluster.CrossTopicMinEdges <= 0 {
		c.Cluster.CrossTopicMinEdges = d.Cluster.CrossTopicMinEdges
	}
	if c.PDF.TextTool == "" {
		c.PDF.TextTool = d.PDF.TextTool
	}
	if c.Browser.Timeout == "" {
		c.Browser.Timeout = d.Browser.Timeout
	}
	if c.Browser.Wait == "" {
		c.Browser.Wait = d.Browser.Wait
	}
	if c.Browser.WaitUntil == "" {
		c.Browser.WaitUntil = d.Browser.WaitUntil
	}
	if c.OCR.Rasterizer == "" {
		c.OCR.Rasterizer = d.OCR.Rasterizer
	}
	if c.OCR.Tesseract == "" {
		c.OCR.Tesseract = d.OCR.Tesseract
	}
	if len(c.OCR.Languages) == 0 {
		c.OCR.Languages = d.OCR.Languages
	}
	c.Language.UI = normalizeLanguage(c.Language.UI, d.Language.UI)
	c.Language.Claims = normalizeLanguage(c.Language.Claims, d.Language.Claims)
	c.Language.Summary = normalizeLanguage(c.Language.Summary, d.Language.Summary)
	// The OpenAI key/base URL are read from the environment even when the config
	// file has no `openai:` block, so OPENAI_API_KEY just works.
	if c.OpenAI.APIKey == "" {
		if v := os.Getenv("OPENAI_API_KEY"); v != "" {
			c.OpenAI.APIKey, env["openai.api_key"] = v, "OPENAI_API_KEY"
		}
	}
	if c.OpenAI.APIKeyCompile == "" {
		if v := os.Getenv("OPENAI_API_KEY_COMPILE"); v != "" {
			c.OpenAI.APIKeyCompile, env["openai.api_key_compile"] = v, "OPENAI_API_KEY_COMPILE"
		}
	}
	if c.OpenAI.APIKeyReason == "" {
		if v := os.Getenv("OPENAI_API_KEY_REASON"); v != "" {
			c.OpenAI.APIKeyReason, env["openai.api_key_reason"] = v, "OPENAI_API_KEY_REASON"
		}
	}
	if c.OpenAI.BaseURL == "" {
		if v := os.Getenv("OPENAI_BASE_URL"); v != "" {
			c.OpenAI.BaseURL, env["openai.base_url"] = v, "OPENAI_BASE_URL"
		}
	}
	if c.OpenAI.BaseURLCompile == "" {
		if v := os.Getenv("OPENAI_BASE_URL_COMPILE"); v != "" {
			c.OpenAI.BaseURLCompile, env["openai.base_url_compile"] = v, "OPENAI_BASE_URL_COMPILE"
		}
	}
	if c.OpenAI.BaseURLReason == "" {
		if v := os.Getenv("OPENAI_BASE_URL_REASON"); v != "" {
			c.OpenAI.BaseURLReason, env["openai.base_url_reason"] = v, "OPENAI_BASE_URL_REASON"
		}
	}
	// Models resolve env → yaml → default, so a shared endpoint (e.g. opencode Zen,
	// which does not serve gpt-4o-mini) is one env var away.
	if v := os.Getenv("OPENAI_MODEL"); v != "" {
		c.OpenAI.ModelCompile = v
		c.OpenAI.ModelReason = v
		env["openai.model_compile"], env["openai.model_reason"] = "OPENAI_MODEL", "OPENAI_MODEL"
	}
	if v := os.Getenv("OPENAI_MODEL_COMPILE"); v != "" {
		c.OpenAI.ModelCompile, env["openai.model_compile"] = v, "OPENAI_MODEL_COMPILE"
	}
	if v := os.Getenv("OPENAI_MODEL_REASON"); v != "" {
		c.OpenAI.ModelReason, env["openai.model_reason"] = v, "OPENAI_MODEL_REASON"
	}
	if v := os.Getenv("OPENAI_REASONING_EFFORT_COMPILE"); v != "" {
		c.OpenAI.ReasoningEffortCompile, env["openai.reasoning_effort_compile"] = v, "OPENAI_REASONING_EFFORT_COMPILE"
	}
	if v := os.Getenv("OPENAI_REASONING_EFFORT_REASON"); v != "" {
		c.OpenAI.ReasoningEffortReason, env["openai.reasoning_effort_reason"] = v, "OPENAI_REASONING_EFFORT_REASON"
	}
	// The distill step is its own knob: deciding what ONE claim is is the only judgement call in
	// the mechanical phases, so it is the one worth raising to "low".
	if v := os.Getenv("OPENAI_REASONING_EFFORT_DISTILL"); v != "" {
		c.OpenAI.ReasoningEffortDistill, env["openai.reasoning_effort_distill"] = v, "OPENAI_REASONING_EFFORT_DISTILL"
	}
	// Deployment knobs: how patient the caller is with a shared endpoint. They are reachable from
	// the environment for the same reason the models are — a shared endpoint is often one env var
	// away from working, and a dev's .env is where that lives.
	if v := os.Getenv("OPENAI_TIMEOUT"); v != "" {
		c.OpenAI.Timeout, env["openai.timeout"] = v, "OPENAI_TIMEOUT"
	}
	if v := os.Getenv("OPENAI_RETRIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			c.OpenAI.Retries, env["openai.retries"] = n, "OPENAI_RETRIES"
		}
	}
	if v := os.Getenv("OPENAI_RETRY_BACKOFF"); v != "" {
		c.OpenAI.RetryBackoff, env["openai.retry_backoff"] = v, "OPENAI_RETRY_BACKOFF"
	}
	// Only now, after the environment has been read: a shared OPENAI_API_KEY fills c.OpenAI.APIKey
	// above, and a copy made before that read would leave the compile phase without a key.
	c.InheritOpenAIPhases()
	return env
}

// InheritOpenAIPhases fills what a phase leaves empty from the shared OpenAI settings: the compile
// and the reason phase each take the shared api_key and base_url, and distill takes the compile
// reasoning effort.
//
// It must run AFTER the environment has been read. The shared key may come from OPENAI_API_KEY rather
// than the file, so inheriting before that read copies an empty string and the phase ends up with no
// gateway at all — the app then runs with "agent disabled" although the key is set (a .env-only
// install hit exactly that). An explicit per-phase value, from the file or the environment, wins.
//
// Build calls it too, so a Config assembled in code (a test, a caller of the registry) cannot skip a
// step that only the loader would have taken.
func (c *Config) InheritOpenAIPhases() {
	if c.OpenAI.APIKeyCompile == "" {
		c.OpenAI.APIKeyCompile = c.OpenAI.APIKey
	}
	if c.OpenAI.APIKeyReason == "" {
		c.OpenAI.APIKeyReason = c.OpenAI.APIKey
	}
	if c.OpenAI.BaseURLCompile == "" {
		c.OpenAI.BaseURLCompile = c.OpenAI.BaseURL
	}
	if c.OpenAI.BaseURLReason == "" {
		c.OpenAI.BaseURLReason = c.OpenAI.BaseURL
	}
	if c.OpenAI.ReasoningEffortDistill == "" {
		c.OpenAI.ReasoningEffortDistill = c.OpenAI.ReasoningEffortCompile
	}
}

// normalizeLanguage trims and lower-cases one language code, falling back to the default when the
// value is empty. A code the app does not know is still accepted: it is handed to the model as a
// language name hint, and a wrong guess is corrected in the config rather than silently ignored.
func normalizeLanguage(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return fallback
	}
	return value
}

// VaultRoot returns the absolute vault root.
func (c Config) VaultRoot() string { return expandHome(c.Vault.Root) }

// SourcesDir returns the absolute sources directory.
func (c Config) SourcesDir() string { return filepath.Join(c.VaultRoot(), c.Vault.Sources) }

// InboxDir returns the absolute drop zone directory.
func (c Config) InboxDir() string { return filepath.Join(c.VaultRoot(), c.Vault.Inbox) }

// AtomsDir returns the absolute atoms directory.
func (c Config) AtomsDir() string { return filepath.Join(c.VaultRoot(), c.Vault.Atoms) }

// WikiDir returns the absolute wiki-page directory.
func (c Config) WikiDir() string { return filepath.Join(c.VaultRoot(), c.Vault.Wiki) }

// ClustersDir returns the absolute association-layer directory.
func (c Config) ClustersDir() string { return filepath.Join(c.VaultRoot(), c.Vault.Clusters) }

// AsksDir returns the absolute saved-query directory. It is a record area, not a cache: the Ask
// view's questions and answers live in the vault.
func (c Config) AsksDir() string {
	dir := strings.TrimSpace(c.Vault.Asks)
	if dir == "" {
		dir = "asks"
	}
	return filepath.Join(c.VaultRoot(), dir)
}

// CommandsDir returns the absolute assistant directory. It is a record area with an expiry: the
// consistency job moves commands older than `assistant.retention` to the trash.
func (c Config) CommandsDir() string {
	dir := strings.TrimSpace(c.Vault.Commands)
	if dir == "" {
		dir = "commands"
	}
	return filepath.Join(c.VaultRoot(), dir)
}

// VocabularyDir returns the absolute vocabulary directory: one file per namespace, holding the
// canonical names and what they absorbed.
func (c Config) VocabularyDir() string {
	dir := strings.TrimSpace(c.Vault.Vocabulary)
	if dir == "" {
		dir = "vocabulary"
	}
	return filepath.Join(c.VaultRoot(), dir)
}

// InterestsDir returns the absolute interests directory: one Markdown file per standing rule.
func (c Config) InterestsDir() string {
	dir := strings.TrimSpace(c.Vault.Interests)
	if dir == "" {
		dir = "interests"
	}
	return filepath.Join(c.VaultRoot(), dir)
}

// AutomationsDir returns the absolute automations directory: one Markdown record per standing
// question.
func (c Config) AutomationsDir() string {
	dir := strings.TrimSpace(c.Vault.Automations)
	if dir == "" {
		dir = "automations"
	}
	return filepath.Join(c.VaultRoot(), dir)
}

// derivedDir is the vault's hidden app-state directory. It holds what is not about one single
// source: the favicons (two sources of one host share an icon) and the reader's seen watermark,
// which is a record rather than a cache but is likewise no knowledge of the vault.
//
// Everything that belongs to ONE source lives next to that source instead
// (sources/<ab>/<cd>/<hash>.md · .meta · .outline · .log), and the index database sits in the
// vault root. So a source is one folder entry with its whole story, deleting it deletes the story,
// and the vault travels — or is switched — as a whole.
func (c Config) derivedDir() string {
	return filepath.Join(c.VaultRoot(), ".thought-keeper")
}

// IndexDB returns the absolute index database path: the VAULT ROOT (index.path is relative to it).
// An absolute path is honoured, so a setup from before this decision keeps its location.
func (c Config) IndexDB() string {
	p := strings.TrimSpace(c.Index.Path)
	if p == "" {
		return filepath.Join(c.VaultRoot(), "index.db")
	}
	if strings.HasPrefix(p, "~") || filepath.IsAbs(p) {
		return expandHome(p)
	}
	return filepath.Join(c.VaultRoot(), p)
}

// ReaderDir returns the absolute reader-state directory: the shared seen watermark lives here,
// hidden with the app's other state. It is a RECORD, not a cache: reindex never touches it.
func (c Config) ReaderDir() string {
	return filepath.Join(c.derivedDir(), "reader")
}

// FaviconsDir returns the absolute favicon store directory (the vault's hidden cache).
func (c Config) FaviconsDir() string {
	p := strings.TrimSpace(c.Index.Favicons)
	if p == "" {
		return filepath.Join(c.derivedDir(), "favicons")
	}
	if strings.HasPrefix(p, "~") || filepath.IsAbs(p) {
		return expandHome(p)
	}
	return filepath.Join(c.derivedDir(), p)
}

// DefaultPath returns $XDG_CONFIG_HOME/thought-keeper/config.yaml.
func DefaultPath() string {
	return filepath.Join(configDir(), "thought-keeper", "config.yaml")
}

// RuntimeDir returns $XDG_RUNTIME_DIR/thought-keeper (falling back to the temp dir).
func RuntimeDir() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "thought-keeper")
	}
	return filepath.Join(os.TempDir(), "thought-keeper")
}

// EndpointPath returns the runtime file that publishes the running instance address.
func EndpointPath() string { return filepath.Join(RuntimeDir(), "endpoint") }

func configDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir() //nolint:errcheck // best effort; the caller handles the empty result
	return filepath.Join(home, ".config")
}

// The derived data lives in the vault. These defaults are RELATIVE on purpose: an unconfigured setup
// keeps its index in the vault root and its cache beside it, so moving or switching a vault moves
// everything that belongs to it. config.example.yaml shows the same.
const (
	defaultIndexPath    = "index.db"
	defaultFaviconsPath = "favicons"
)

// expandHome resolves a leading ~ to the user's home directory.
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// RunTimeoutDuration is the hard ceiling of one run (document or cluster pass) as a duration.
func (c PipelineConfig) RunTimeoutDuration() time.Duration {
	d, err := time.ParseDuration(c.RunTimeout)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}
