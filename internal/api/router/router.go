// Package router wires the chi router: the JSON API under /api/v1 and the embedded
// PWA for everything else (same origin — no CORS, no token).
package router

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/handlers"
	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// Gate is the pipeline's ordering rule as HTTP middleware. A SHARED request may run beside the
// document steps; an EXCLUSIVE one rewrites the vault and waits for them (and for the cluster step).
// The router applies it to the synchronous write endpoints; the async workers take the same gate
// themselves. A nil Gate (tests) is a no-op.
type Gate interface {
	Shared(http.Handler) http.Handler
	Exclusive(http.Handler) http.Handler
}

// Deps are the handlers the router mounts.
type Deps struct {
	Status handlers.StatusProvider
	// Config is the running configuration for the Config overlay; ConfigWriter is its patch endpoint.
	// Nil (a hand-built router) means the route is not registered.
	Config       handlers.ConfigProvider
	ConfigWriter handlers.ConfigWriter
	Sources      handlers.SourcesHandler
	Add          handlers.AddHandler
	URL          handlers.URLHandler
	Reindex      handlers.ReindexHandler
	Vocabulary   handlers.VocabularyHandler
	Tree         handlers.TreeHandler
	Atoms        handlers.AtomHandler
	Wiki         handlers.WikiHandler
	Interests    handlers.InterestHandler
	Search       handlers.SearchHandler
	Asks         handlers.AskHandler
	// Automations is the reader's standing-question manager. Its writes publish their own frame, so
	// the route is exempt from the coarse publish net.
	Automations handlers.AutomationHandler
	// Reader is the shared reader state: one seen instant per batch. Opening the Sources list settles
	// the source batch, opening the Ask list the answer batch, and both for every client. It
	// publishes its own SSE frame, so the other windows clear their marks at once.
	Reader handlers.ReaderHandler
	// Commands is the assistant: one utterance in, one address out. It publishes its own SSE frame,
	// so a client that did not send the request still follows it.
	Commands handlers.CommandHandler
	Query    handlers.QueryHandler
	Lint     handlers.LintHandler
	Events   handlers.SSEHandler
	// Pipeline serves the GLOBAL status: which of the four separated steps is running, and queues
	// the cluster step by hand.
	Pipeline  handlers.PipelineHandler
	Cluster   handlers.ClusterHandler
	Reconcile handlers.ReconcileHandler
	Gate      Gate
	// Repairing reports whether the index is being rebuilt. The API serves immediately on start, but
	// an index rebuild runs before the vault accepts writes: reads answer from the vault, changes
	// wait for a consistent index. Nil means "never repairing".
	Repairing func() bool
	Log       *slog.Logger
}

// readOnlyWhileRebuilding refuses every mutation while the index is being rebuilt. The request is
// valid and will be valid again, so the answer is 503 with a Retry-After — not a 409 that would read
// like a mistake the client made.
func readOnlyWhileRebuilding(repairing func() bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if repairing == nil || !repairing() {
				next.ServeHTTP(w, r)
				return
			}
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Retry-After", "5")
			payloads.WriteError(w, types.New("repairing",
				"the vault is being rebuilt — reads work, changes wait until the index is consistent",
				types.ErrRepairing))
		})
	}
}

// noopGate is the fallback for a router built by hand (tests): every request passes.
type noopGate struct{}

func (noopGate) Shared(next http.Handler) http.Handler    { return next }
func (noopGate) Exclusive(next http.Handler) http.Handler { return next }

// New builds the application router. web serves the embedded PWA.
func New(deps Deps, web http.Handler) http.Handler {
	if deps.Gate == nil {
		deps.Gate = noopGate{}
	}
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	if deps.Log != nil {
		r.Use(requestLogger(deps.Log))
	}
	// A write that is synchronous and quiet still changed something: tell every connected client, so no
	// window keeps a stale picture until somebody reloads by hand (see publishWrites).
	r.Use(publishWrites(deps.Events.Hub))

	r.Route("/api/v1", func(r chi.Router) {
		// The API is a local live view: a cached answer to "what is in my vault?" is a lie. This
		// also keeps a transient empty or 404 answer from being reused until a hard reload. The
		// favicon and SSE handlers override it with their own policy.
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, req)
			})
		})
		// A rebuild is a write of the index: reads keep working, every change is refused until it is
		// done. The embedded PWA's own assets are outside this group and always load.
		r.Use(readOnlyWhileRebuilding(deps.Repairing))
		r.Get("/status", handlers.StatusHandler{Provider: deps.Status}.Get)
		// The Config overlay's read and write: the running configuration with each value's origin,
		// the file it came from, and whether the file on disk still matches. A read of the process, so
		// the repair guard is irrelevant; the PUT rewrites the YAML and queues an in-process apply.
		configHandler := handlers.ConfigHandler{Provider: deps.Config, Writer: deps.ConfigWriter}
		if deps.Config != nil {
			r.Get("/config", configHandler.Get)
		}
		if deps.ConfigWriter != nil {
			r.Put("/config", configHandler.Put)
			r.Post("/config/reload", configHandler.Reload)
		}
		// The global pipeline status: documents (capture/outline/distill) or the cluster step —
		// never both, which is the whole point of the strict separation.
		r.Get("/pipeline", deps.Pipeline.Get)
		// Step 4 by hand. Steps 1..3 are per source (add / rebuild-tree / distill); this is the one
		// step that belongs to the whole vault.
		r.Post("/cluster", deps.Cluster.Post)
		// The consistency job by hand: the same pass the periodic worker runs. It deletes claims, so
		// it is a vault write: exclusive, never beside a document step.
		r.With(deps.Gate.Exclusive).Post("/reconcile", deps.Reconcile.Post)
		r.Get("/sources", deps.Sources.List)
		// The Sources lens's facets: the tag cloud and the attached count. Static, before the
		// {hash} route, so a hash can never shadow it.
		r.Get("/sources/facets", deps.Sources.ListFacets)
		// The Start statistic: the batch behind one instant, counted by source and named by the MAIN
		// source that owns it. Static, like the facets.
		r.Get("/sources/activity", deps.Sources.ListActivity)
		// Whether the URLs a page links to already ARE sources: the read behind rewriting a wiki
		// page's or a sitemap's links to the vault's own pages. Static, like the facets.
		r.Get("/sources/resolve", deps.Sources.ResolveLinks)
		r.Get("/sources/{hash}", deps.Sources.Get)
		r.Get("/sources/{hash}/tree", deps.Tree.Get)
		// The Sub-sources tab: sitemap pages or a wiki page's linked URLs.
		r.Get("/sources/{hash}/children", deps.Sources.Children)
		// Human labels on a source; the source-tags vocabulary observes them.
		r.With(deps.Gate.Shared).Put("/sources/{hash}/tags", deps.Sources.PutTags)
		// The reader's own marks: the star and the read-later queue. They are metadata writes, not
		// derivations, so they take the shared side of the gate.
		r.With(deps.Gate.Shared).Put("/sources/{hash}/favorite", deps.Sources.PutFavorite)
		r.With(deps.Gate.Shared).Delete("/sources/{hash}/favorite", deps.Sources.DeleteFavorite)
		r.With(deps.Gate.Shared).Put("/sources/{hash}/read-later", deps.Sources.PutReadLater)
		r.With(deps.Gate.Shared).Delete("/sources/{hash}/read-later", deps.Sources.DeleteReadLater)
		// The source page's rail: which of the reader's interests fit this source, with evidence.
		r.Get("/sources/{hash}/interests", deps.Sources.ListInterests)
		// The Summary tab: the derived overview, and the run that writes it.
		r.Get("/sources/{hash}/summary", deps.Sources.SummaryText)
		r.Post("/sources/{hash}/summary", deps.Sources.SummaryPost)
		// The DOCUMENT run of one source: outline if needed → distill. (The cluster step has its own
		// endpoint below: step 4 runs over the whole vault, never per source.)
		r.Post("/sources/{hash}/distill", deps.Sources.DistillPost)
		// Step 1 again (extract, render, name) — the outline follows, so the order holds.
		r.Post("/sources/{hash}/capture", deps.Sources.Capture)
		// Refresh ONE URL source now: a feed or a sitemap re-expands its list, a page is re-fetched.
		// A refresh replaces the snapshot and resets the derivation: it waits for the document steps
		// like any other rewrite of the vault (a page fetched under a running distill is the race the
		// feed copy showed).
		r.With(deps.Gate.Exclusive).Post("/sources/{hash}/refresh", deps.URL.PostOne)
		// Try the URL again even when its snapshot was attached by hand. It may replace the snapshot
		// and reset the derivation (claims and tree), so it takes the exclusive side.
		r.With(deps.Gate.Exclusive).Post("/sources/{hash}/refetch", deps.URL.Refetch)
		// A human-supplied snapshot for a URL the app could not read (a login wall, a paywall). The
		// URL stays the address; the file becomes the snapshot. Replacing one resets the old
		// derivation, so the write is exclusive.
		r.With(deps.Gate.Exclusive).Post("/sources/{hash}/attach", deps.Sources.Attach)
		// The single-source outline writes the tree rows and can correct a derivation: exclusive.
		r.With(deps.Gate.Exclusive).Post("/sources/{hash}/rebuild-tree", deps.Tree.RebuildOne)
		// A reset deletes claims, tree rows and part records: exclusive, so it cannot race a run.
		r.With(deps.Gate.Exclusive).Post("/sources/{hash}/reset", deps.Sources.ResetSource)
		r.Get("/sources/{hash}/nodes/{node}", deps.Tree.GetNode)
		r.Get("/sources/{hash}/atoms", deps.Atoms.ListSourceAtoms)
		r.Get("/sources/{hash}/raw", deps.Sources.Raw)
		r.Get("/sources/{hash}/log", deps.Sources.LogText)
		r.Get("/sources/{hash}/favicon", deps.Sources.FaviconServe)
		r.With(deps.Gate.Exclusive).Delete("/sources/{hash}", deps.Sources.DeleteSource)
		r.With(deps.Gate.Shared).Post("/add", deps.Add.Post)
		r.Post("/add-urls", deps.URL.PostMany)
		r.With(deps.Gate.Exclusive).Post("/reindex", deps.Reindex.Post)
		r.With(deps.Gate.Exclusive).Post("/rebuild-trees", deps.Tree.Rebuild)
		r.With(deps.Gate.Shared).Post("/refresh-urls", deps.URL.Post)

		r.Get("/vocabulary", deps.Vocabulary.Get)
		r.Post("/vocabulary/curate", deps.Vocabulary.Curate)
		r.Post("/vocabulary/coarsen", deps.Vocabulary.Coarsen)
		r.Post("/vocabulary/retopic", deps.Vocabulary.Rebranch)
		r.Post("/vocabulary/rebranch", deps.Vocabulary.Rebranch)
		// Wiki pages are user-authored Markdown. A save writes the page and its source
		// representation; the old derivation is cleared and the pipeline is pumped in the
		// background, so a save never waits for the gate.
		r.Get("/wiki", deps.Wiki.ListPages)
		r.Get("/wiki/{id}", deps.Wiki.GetPage)
		r.Post("/wiki", deps.Wiki.Create)
		r.Put("/wiki/{id}", deps.Wiki.Update)
		r.With(deps.Gate.Shared).Put("/wiki/{id}/favorite", deps.Wiki.PutFavorite)
		r.With(deps.Gate.Shared).Delete("/wiki/{id}/favorite", deps.Wiki.DeleteFavorite)
		r.With(deps.Gate.Exclusive).Delete("/wiki/{id}", deps.Wiki.DeletePage)

		// The reader's standing interest rules. The manager is an overlay; the preview is the
		// calibration (a read, no write); the correction is one source and one rule.
		r.Get("/interests", deps.Interests.List)
		r.With(deps.Gate.Shared).Post("/interests", deps.Interests.Post)
		r.Post("/interests/preview", deps.Interests.Preview)
		r.With(deps.Gate.Shared).Put("/interests/{slug}", deps.Interests.Put)
		r.With(deps.Gate.Shared).Delete("/interests/{slug}", deps.Interests.Delete)
		r.With(deps.Gate.Shared).Put("/interests/{slug}/sources/{hash}", deps.Interests.PutSource)
		r.Get("/topics/claims", deps.Atoms.ListClaimTopics)
		r.Get("/atoms", deps.Atoms.ListAtoms)
		// The same claim written more than once: what is there (GET) and the collapse (POST).
		r.Get("/atoms/duplicates", deps.Atoms.GetAtomDuplicates)
		r.With(deps.Gate.Exclusive).Post("/atoms/collapse", deps.Atoms.PostAtomCollapse)
		r.Get("/atoms/{id}", deps.Atoms.Get)
		r.Get("/atoms/{id}/related", deps.Atoms.GetRelated)
		// The claim's cluster PEERS. There is no cluster view: a cluster is an association, not a
		// destination, and this is the only place it becomes visible.
		r.Get("/atoms/{id}/cluster", deps.Atoms.GetRelated)

		r.Get("/runs/{id}", deps.Atoms.GetRun)

		r.Get("/asks", deps.Asks.List)
		// The unseen answer batch: static, so it is registered before the {id} route.
		r.Get("/asks/unseen", deps.Asks.Unseen)
		r.Get("/asks/{id}", deps.Asks.GetOne)
		r.Delete("/asks/{id}", deps.Asks.DeleteOne)

		// The reader's standing questions. The definition is a record write, not a pipeline step, so
		// it takes no gate; "run now" queues an ordinary Ask.
		r.Get("/automations", deps.Automations.List)
		r.Post("/automations", deps.Automations.Post)
		r.Put("/automations/{slug}", deps.Automations.Put)
		r.Delete("/automations/{slug}", deps.Automations.Delete)
		r.Post("/automations/{slug}/run", deps.Automations.RunNow)

		// The assistant. A command is a read of the vault that ANSWERS with a UI state: it resolves,
		// records and publishes, and never writes to the vault itself.
		r.Post("/commands", deps.Commands.Post)
		r.Get("/commands", deps.Commands.List)
		r.Get("/commands/{id}", deps.Commands.GetOne)
		r.Delete("/commands/{id}", deps.Commands.DeleteOne)

		// The reader's shared seen instants, one per batch. Opening the Sources list settles
		// `sources_seen_at`, opening the Ask list `asks_seen_at`; the record is app state, not a
		// pipeline write, so it takes no gate. The repair guard still applies: both instants move to
		// the index's newest arrival or answer.
		r.Get("/reader", deps.Reader.Get)
		r.Post("/reader/active", deps.Reader.Activate)

		r.Get("/search", deps.Search.Get)
		r.Post("/query", deps.Query.Post)
		r.Post("/lint", deps.Lint.Post)
		r.Get("/lint/findings", deps.Lint.ListFindings)
		r.Get("/events", deps.Events.Stream)
	})

	// Everything that is not the API is served by the static PWA handler. The UI
	// uses hash routing, so the handler returns real 404s for unknown files (no SPA
	// fallback); API misses get a JSON error.
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			payloads.WriteError(w, types.ErrNotFound)
			return
		}
		web.ServeHTTP(w, req)
	})

	return r
}

// requestLogger logs writes and failed requests at info, everything else at debug.
//
// A successful read is not an event. The PWA is event-driven and re-reads a container whenever the
// server says it changed, so logging reads at info turned a pipeline run into a wall of HTTP lines
// that hid the run itself. The SSE connection is the exception: a stream that opens and closes is a
// disconnect worth seeing.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			level := slog.LevelInfo
			p := r.URL.Path
			read := r.Method == http.MethodGet || r.Method == http.MethodHead
			// A favicon that does not exist is expected for a source without one; the browser asks
			// for it once per row and falls back to a glyph.
			missingFavicon := read && strings.HasSuffix(p, "/favicon") && ww.Status() == http.StatusNotFound
			switch {
			case !strings.HasPrefix(p, "/api/"):
				level = slog.LevelDebug // static assets
			case read && p != "/api/v1/events" && (ww.Status() < http.StatusBadRequest || missingFavicon):
				level = slog.LevelDebug // a successful read, not a change
			}
			log.Log(r.Context(), level, "http",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"dur", time.Since(start).Round(time.Millisecond).String(),
			)
		})
	}
}
