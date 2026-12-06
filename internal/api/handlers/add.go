package handlers

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/listing"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/partialentities"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// maxUploadBytes caps a browser upload (drag & drop / file picker).
const maxUploadBytes = 100 << 20

// AddHandler serves POST /api/v1/add. Three shapes are accepted:
//   - JSON {"path": "..."}      — a file already on the machine
//   - JSON {"url": "..."}       — fetch a page and snapshot it locally
//   - multipart/form-data       — a browser upload (drag & drop), field "file"
//
// Intake is fast (hashing, or one fetch), so it is synchronous; the slow, agent
// backed work happens later through a run.
type AddHandler struct {
	Intake usecases.IntakeService
	URL    usecases.URLAdder
	// URLManual adds a link the human typed, which wins over an owner.
	URLManual usecases.URLManualAdder
	// OnAdded is called after a successful intake so the app can schedule tree
	// building off the request path.
	OnAdded func(hash string)
	// OnReplaced is called when this add replaced a source's snapshot with different text. The app
	// rebuilds the derivation (exclusive); OnAdded must not also run for it.
	OnReplaced func(hash, reason string)
	// Children claims and fetches the pages a sitemap, a feed or a listing declared. It is background
	// work: the parent source is already stored when this is called.
	Children ChildScheduler
}

// ChildScheduler queues the pages a sitemap, feed or listing source declared. The children are
// claimed the same way; the REFRESH is what differs (a sitemap is reconciled 1:1, a feed and a
// listing are only extended).
type ChildScheduler interface {
	ScheduleSitemapURLs(parentHash string, urls []string)
	ScheduleFeedURLs(parentHash string, urls []string)
	ScheduleListingURLs(parentHash string, urls []string)
	ScheduleListingWalk(parentHash, next string, seed []listing.Item)
}

// Post adds a source from a path, a URL or an upload.
func (h AddHandler) Post(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		h.upload(w, r)
		return
	}

	var req payloads.AddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		payloads.WriteError(w, types.New("invalid_body", "invalid JSON body", err))
		return
	}
	if url := strings.TrimSpace(req.URL); url != "" {
		if h.URL == nil {
			payloads.WriteError(w, types.New("not_implemented", "url intake is not configured", types.ErrNotImplemented))
			return
		}
		choice := usecases.ListingAuto
		if req.Listing != nil {
			choice = usecases.ListingNo
			if *req.Listing {
				choice = usecases.ListingConfirm
			}
		}
		src, err := h.URLManual(r.Context(), url, req.Bookmark, choice)
		if err != nil {
			payloads.WriteError(w, err)
			return
		}
		h.finish(w, src)
		return
	}
	if req.Path == "" {
		payloads.WriteError(w, types.New("invalid_body", "path or url is required", types.ErrInvalidURL))
		return
	}
	info, err := os.Stat(req.Path)
	if err != nil {
		payloads.WriteError(w, types.New("invalid_body", "cannot read path: "+err.Error(), err))
		return
	}
	if info.IsDir() {
		payloads.WriteError(w, types.New(
			"unsupported_source",
			"a folder is not a source: point at individual .md, .pdf, .txt or .epub files (a source is one immutable file)",
			types.ErrUnsupportedSource,
		))
		return
	}
	if !info.Mode().IsRegular() {
		payloads.WriteError(w, types.New("unsupported_source", "only regular files can be added", types.ErrUnsupportedSource))
		return
	}
	f, err := os.Open(req.Path)
	if err != nil {
		payloads.WriteError(w, types.New("invalid_body", "cannot open path: "+err.Error(), err))
		return
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a close or an unlock has nothing left to report

	src, err := h.Intake(r.Context(), usecases.IntakeInput{Name: filepath.Base(req.Path), Reader: f})
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.finish(w, src)
}

// upload handles a browser multipart upload.
func (h AddHandler) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	file, header, err := r.FormFile("file")
	if err != nil {
		payloads.WriteError(w, types.New("invalid_body", "no file field in the upload", types.ErrUnsupportedSource))
		return
	}
	defer func() { _ = file.Close() }()

	src, err := h.Intake(r.Context(), usecases.IntakeInput{Name: header.Filename, Reader: file})
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.finish(w, src)
}

func (h AddHandler) finish(w http.ResponseWriter, src partialentities.PartialSource) {
	w.Header().Set("Location", "/api/v1/sources/"+src.Hash)
	if src.NeedsReset {
		if h.OnReplaced != nil {
			h.OnReplaced(src.Hash, "the page replaced the stored snapshot — the derivation was rebuilt")
		}
	} else if h.OnAdded != nil {
		h.OnAdded(src.Hash)
	}
	if h.Children != nil {
		if len(src.SitemapURLs) > 0 {
			h.Children.ScheduleSitemapURLs(src.Hash, src.SitemapURLs)
		}
		if len(src.RSSURLs) > 0 {
			h.Children.ScheduleFeedURLs(src.Hash, src.RSSURLs)
		}
		if len(src.ListingURLs) > 0 {
			h.Children.ScheduleListingURLs(src.Hash, src.ListingURLs)
		}
		if src.ListingNext != "" {
			h.Children.ScheduleListingWalk(src.Hash, src.ListingNext, src.ListingItems)
		}
	}
	payloads.WriteJSON(w, http.StatusCreated, payloads.SourceFromPartial(src))
}
