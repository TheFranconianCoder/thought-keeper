package usecases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// RetitleResult reports what a correction did. Bytes says the snapshot was rewritten, Shifted how
// many node references moved with it, and Skipped why nothing happened (when it did not).
type RetitleResult struct {
	Hash    string
	Title   string
	Bytes   bool
	Shifted int
	Skipped string
}

// Retitle applies a page's declared title to its RECORD and to its snapshot's frontmatter. It is a
// CORRECTION, never an event (docs/adr/0012): the readable body stays byte-identical, so the drift,
// the node texts and the claims are untouched, and no change time or change record is written.
//
// A node's text is an ABSOLUTE byte range into the snapshot, frontmatter included. A frontmatter that
// grows or shrinks therefore moves every reference by the same delta; the object and the outline
// sidecar are written TOGETHER, under the caller's exclusive gate. The object goes first: a crash
// between the two leaves references that the node-text check resolves as stale, never as garbled text.
func (uc Trees) Retitle(ctx context.Context, hash, title string) (RetitleResult, error) {
	res := RetitleResult{Hash: hash, Title: strings.TrimSpace(title)}
	if res.Title == "" {
		res.Skipped = "the title is empty"
		return res, nil
	}
	if uc.Index == nil || uc.Store == nil {
		res.Skipped = "the retitle is not wired"
		return res, nil
	}
	src, err := uc.Index.GetSourceByHash(ctx, hash)
	if err != nil {
		return res, err
	}
	switch {
	case src.Kind != entities.SourceKindURL:
		res.Skipped = "not a URL source"
		return res, nil
	case src.Path == "":
		res.Skipped = "the link has not been fetched"
		return res, nil
	case src.Bookmark:
		res.Skipped = "a collected link has no page to retitle"
		return res, nil
	}
	if strings.TrimSpace(src.Title) == res.Title {
		res.Skipped = "the title is already set"
		return res, nil
	}

	raw, err := readObject(uc.Store, hash, src.Ext)
	if err != nil {
		return res, err
	}
	next, delta, hasFrontmatter := retitleSnapshot(raw, res.Title)
	if hasFrontmatter {
		res.Bytes = true
		obj, putErr := uc.Store.PutAt(hash, src.Ext, next)
		if putErr != nil {
			return res, putErr
		}
		res.Shifted = uc.shiftOutline(ctx, hash, next, delta)
		src.Ext, src.Path, src.Bytes = obj.Ext, obj.Path, obj.Bytes
		if err := uc.Index.UpsertSource(ctx, src); err != nil {
			return res, err
		}
	}

	// The record is the title's home: a reindex restores the correction instead of the title a
	// previous outline build named.
	if uc.Steps != nil {
		if setErr := uc.Steps.SetTitle(hash, res.Title); setErr != nil {
			uc.logSource(ctx, hash, "warn", "title", "the retitle could not be recorded",
				map[string]any{"err": setErr})
		}
	} else if err := uc.Index.SetSourceTitle(ctx, hash, res.Title); err != nil {
		return res, err
	}
	uc.logSource(ctx, hash, "info", "title", "the snapshot was retitled; the body did not move",
		map[string]any{"delta": delta, "references": res.Shifted})
	return res, nil
}

// shiftOutline moves every absolute reference in the stored outline by delta and verifies the result
// against the new bytes. It returns how many references moved. A failed verification leaves the old
// sidecar alone and records the outline as pending: the pipeline's rebuild re-anchors it, while the
// node-text check keeps the garbled slice away from a model until then.
func (uc Trees) shiftOutline(ctx context.Context, hash string, next []byte, delta int) int {
	if uc.Trees == nil {
		return 0
	}
	nodes, err := uc.Trees.Read(ctx, hash)
	if err != nil {
		if !errors.Is(err, types.ErrNotFound) {
			uc.logSource(ctx, hash, "warn", "title", "the outline could not be read for the retitle",
				map[string]any{"err": err})
		}
		return 0
	}
	moved, ok := shiftRefs(nodes, delta, len(next))
	if ok && !refsMatch(nodes, next) {
		ok = false
	}
	if !ok {
		recordStep(ctx, uc.Steps, uc.Clock, hash, entities.StepOutline, entities.StepPending,
			"the retitle could not re-anchor the outline", nil)
		uc.logSource(ctx, hash, "warn", "title", "the retitle could not re-anchor the outline",
			map[string]any{"delta": delta})
		return 0
	}
	if err := uc.Trees.Write(ctx, hash, nodes); err != nil {
		uc.logSource(ctx, hash, "warn", "title", "the retitled outline could not be written",
			map[string]any{"err": err})
		return 0
	}
	return moved
}

// readObject reads a source's own bytes.
func readObject(store interfaces.SourceStore, hash, ext string) ([]byte, error) {
	rc, err := store.Open(hash, ext)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }() //nolint:errcheck // a read-only close has nothing to report
	return io.ReadAll(rc)
}

// retitleSnapshot rewrites only the `title:` line inside a snapshot's frontmatter. Everything else is
// copied byte for byte, so the readable body stays identical and the accumulated drift survives. It
// returns the new bytes, the frontmatter delta, and whether a frontmatter was found at all (a snapshot
// without one is not rewritten).
//
// The delimiter scan is the one snapshotBody uses: a YAML parser would have to re-serialize the
// frontmatter and could change bytes it did not mean to touch.
func retitleSnapshot(raw []byte, title string) ([]byte, int, bool) {
	const open = "---\n"
	s := string(raw)
	if !strings.HasPrefix(s, open) {
		return raw, 0, false
	}
	rest := s[len(open):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return raw, 0, false
	}
	frontmatter := rest[:end]
	body := rest[end:]
	line := "title: " + snapshotTitle(title)
	lines := strings.Split(frontmatter, "\n")
	replaced := false
	for i, l := range lines {
		if strings.HasPrefix(l, "title:") {
			lines[i] = line
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append([]string{line}, lines...)
	}
	next := open + strings.Join(lines, "\n") + body
	return []byte(next), len(next) - len(raw), true
}

// shiftRefs adds delta to the TextStart/TextEnd of every text-bearing node. ok is false when a shifted
// range would fall outside [0, size]; the caller then leaves the sidecar alone.
func shiftRefs(nodes []entities.SourceNode, delta, size int) (int, bool) {
	moved := 0
	for i := range nodes {
		n := &nodes[i]
		if n.TextEnd <= n.TextStart {
			continue
		}
		start, end := n.TextStart+delta, n.TextEnd+delta
		if start < 0 || end > size {
			return moved, false
		}
		n.TextStart, n.TextEnd = start, end
		moved++
	}
	return moved, true
}

// refsMatch checks every shifted range against the node's TextHash. A mismatch means the outline
// describes other bytes than the snapshot now holds; it must not be written as if it were anchored.
func refsMatch(nodes []entities.SourceNode, text []byte) bool {
	for _, n := range nodes {
		if n.TextEnd <= n.TextStart || n.TextHash == "" {
			continue
		}
		if n.TextStart < 0 || n.TextEnd > len(text) {
			return false
		}
		if textSliceHash(string(text[n.TextStart:n.TextEnd])) != n.TextHash {
			return false
		}
	}
	return true
}

// textSliceHash is the hash of one resolved node slice — the same value tree.Build stores as TextHash.
func textSliceHash(text string) string {
	if text == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// snapshotTitle puts a title on ONE line and quotes it when YAML needs that. A title with a line break
// must never split the frontmatter or move the body by an undefined amount.
func snapshotTitle(title string) string {
	return yamlScalar(strings.Join(strings.Fields(title), " "))
}
