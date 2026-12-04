package usecases_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/objects"
	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/tree"
)

const retitleSnapshotText = "---\n" +
	"url: https://example.com/retitle\n" +
	"fetched_at: 2026-01-01T00:00:00Z\n" +
	"http_status: 200\n" +
	"title: Short\n" +
	"---\n\n" +
	"# One\n\n" +
	"the first part is here\n\n" +
	"# Two\n\n" +
	"the second part is here\n"

// retitleFixture is one URL source with a snapshot and a two-part outline whose references point into
// that snapshot exactly as tree.Build would leave them.
func retitleFixture(t *testing.T) (usecases.Trees, *fakeIndex, *objects.Store, *tree.Store, *fakeSteps, string, []entities.SourceNode) {
	t.Helper()
	ctx := context.Background()
	raw := "https://example.com/retitle"
	hash := entities.URLHash(raw)
	store := objects.New(t.TempDir())
	if _, err := store.PutAt(hash, ".md", []byte(retitleSnapshotText)); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	idx := newFakeIndex()
	idx.m[hash] = entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "aa/bb/" + hash + ".md", URL: raw, Title: "Short",
		ImportedAt: fixedClock{}.Now(), Meta: `{"url":"` + raw + `"}`,
	}
	one := strings.Index(retitleSnapshotText, "the first part is here")
	two := strings.Index(retitleSnapshotText, "the second part is here")
	nodes := []entities.SourceNode{
		{NodeID: "0", Depth: 0, Ord: 0, Title: "Short"},
		{
			NodeID: "0.1", ParentID: "0", Depth: 1, Ord: 1, Title: "One",
			TextStart: one, TextEnd: one + len("the first part is here"),
			TextHash: sha256Hex("the first part is here"),
		},
		{
			NodeID: "0.2", ParentID: "0", Depth: 1, Ord: 2, Title: "Two",
			TextStart: two, TextEnd: two + len("the second part is here"),
			TextHash: sha256Hex("the second part is here"),
		},
	}
	trees := tree.New(t.TempDir())
	if err := trees.Write(ctx, hash, nodes); err != nil {
		t.Fatalf("outline: %v", err)
	}
	steps := &fakeSteps{index: idx}
	uc := usecases.Trees{Store: store, Index: idx, Trees: trees, Steps: steps, Clock: fixedClock{}}
	return uc, idx, store, trees, steps, hash, nodes
}

// TestRetitleKeepsEveryNodeOnItsText is the regression the ADR exists for: a snapshot's title lives in
// its frontmatter, so a retitle moves the body by the frontmatter's delta. Every absolute reference
// must move with it, or distill reads the wrong slice. Here the title grows a lot; the node texts are
// identical before and after, and each slice still hashes to the node's TextHash.
func TestRetitleKeepsEveryNodeOnItsText(t *testing.T) {
	ctx := context.Background()
	uc, idx, store, trees, steps, hash, before := retitleFixture(t)

	textBeforeOne, err := uc.Node(ctx, hash, "0.1")
	if err != nil {
		t.Fatalf("node before: %v", err)
	}
	textBeforeTwo, err := uc.Node(ctx, hash, "0.2")
	if err != nil {
		t.Fatalf("node before: %v", err)
	}
	oldRaw, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}

	long := "A far longer title than the one the page arrived with, which moves every reference"
	res, err := uc.Retitle(ctx, hash, long)
	if err != nil {
		t.Fatalf("retitle: %v", err)
	}
	if !res.Bytes || res.Shifted != 2 {
		t.Fatalf("retitle = %+v, want the bytes written and two references moved", res)
	}

	after, err := trees.Read(ctx, hash)
	if err != nil {
		t.Fatalf("read outline: %v", err)
	}
	// The exact delta is the retitled snapshot's length minus the old one's; derive it from the file.
	newRaw, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read retitled snapshot: %v", err)
	}
	shift := len(newRaw) - len(oldRaw)
	if shift <= 0 {
		t.Fatalf("a longer title did not move the body forward (shift %d)", shift)
	}
	if idx.m[hash].Bytes != int64(len(newRaw)) {
		t.Errorf("the index bytes = %d, want the retitled object's %d", idx.m[hash].Bytes, len(newRaw))
	}
	for i := 1; i < len(before); i++ {
		if after[i].TextStart != before[i].TextStart+shift || after[i].TextEnd != before[i].TextEnd+shift {
			t.Errorf("node %s = %d..%d, want %d..%d", after[i].NodeID,
				after[i].TextStart, after[i].TextEnd,
				before[i].TextStart+shift, before[i].TextEnd+shift)
		}
	}

	textAfterOne, err := uc.Node(ctx, hash, "0.1")
	if err != nil {
		t.Fatalf("node after: %v", err)
	}
	textAfterTwo, err := uc.Node(ctx, hash, "0.2")
	if err != nil {
		t.Fatalf("node after: %v", err)
	}
	if textAfterOne.Text != textBeforeOne.Text || textAfterTwo.Text != textBeforeTwo.Text {
		t.Errorf("the retitle changed a node's text: %q/%q was %q/%q",
			textAfterOne.Text, textAfterTwo.Text, textBeforeOne.Text, textBeforeTwo.Text)
	}
	for _, n := range after {
		if n.TextEnd <= n.TextStart || n.TextHash == "" {
			continue
		}
		if got := sha256Hex(newRaw[n.TextStart:n.TextEnd]); got != n.TextHash {
			t.Errorf("node %s no longer hashes to its TextHash", n.NodeID)
		}
	}
	if bodyBefore, bodyAfter := snapshotBodyOf(oldRaw), snapshotBodyOf(newRaw); bodyBefore != bodyAfter {
		t.Errorf("the retitle moved the readable body")
	}
	if got := steps.titles[hash]; got != long {
		t.Errorf("the record's title = %q, want the correction", got)
	}
	if got := idx.m[hash].Title; got != long {
		t.Errorf("the index title = %q, want the correction", got)
	}

	// A SHRINKING title moves every reference the other way; the body and the node texts still hold.
	shrunk, err := uc.Retitle(ctx, hash, "Tiny")
	if err != nil {
		t.Fatalf("shrink: %v", err)
	}
	if !shrunk.Bytes || shrunk.Shifted != 2 {
		t.Fatalf("shrink = %+v, want the bytes written and two references moved", shrunk)
	}
	shortRaw, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read shrunk snapshot: %v", err)
	}
	back := len(shortRaw) - len(newRaw)
	if back >= 0 {
		t.Fatalf("a shorter title did not move the body back (shift %d)", back)
	}
	afterShrink, err := trees.Read(ctx, hash)
	if err != nil {
		t.Fatalf("read shrunk outline: %v", err)
	}
	for i := 1; i < len(before); i++ {
		if afterShrink[i].TextStart != after[i].TextStart+back || afterShrink[i].TextEnd != after[i].TextEnd+back {
			t.Errorf("shrunk node %s = %d..%d, want %d..%d", afterShrink[i].NodeID,
				afterShrink[i].TextStart, afterShrink[i].TextEnd,
				after[i].TextStart+back, after[i].TextEnd+back)
		}
	}
	shortNode, err := uc.Node(ctx, hash, "0.1")
	if err != nil {
		t.Fatalf("short node: %v", err)
	}
	if shortNode.Text != textBeforeOne.Text {
		t.Errorf("the shrinking retitle changed a node's text: %q", shortNode.Text)
	}
}

// TestRetitleIsIdempotentAndSkipsWhatItCannotDo: the same title twice writes nothing the second time,
// and an empty title, a bookmark or a queued link is skipped with a reason.
func TestRetitleIsIdempotentAndSkipsWhatItCannotDo(t *testing.T) {
	ctx := context.Background()
	uc, idx, store, _, steps, hash, _ := retitleFixture(t)

	if _, err := uc.Retitle(ctx, hash, "A new title"); err != nil {
		t.Fatalf("first retitle: %v", err)
	}
	res, err := uc.Retitle(ctx, hash, "A new title")
	if err != nil {
		t.Fatalf("second retitle: %v", err)
	}
	if res.Bytes || res.Skipped == "" {
		t.Errorf("a repeated retitle wrote again: %+v", res)
	}

	if res, err = uc.Retitle(ctx, hash, "   "); err != nil || res.Skipped == "" {
		t.Errorf("an empty title was not skipped: %+v (%v)", res, err)
	}

	bookmark := idx.m[hash]
	bookmark.Bookmark = true
	idx.m[hash] = bookmark
	if res, err = uc.Retitle(ctx, hash, "Another title"); err != nil || res.Skipped == "" {
		t.Errorf("a bookmark was not skipped: %+v (%v)", res, err)
	}

	queued := idx.m[hash]
	queued.Bookmark, queued.Path = false, ""
	idx.m[hash] = queued
	if res, err = uc.Retitle(ctx, hash, "Yet another title"); err != nil || res.Skipped == "" {
		t.Errorf("a queued link was not skipped: %+v (%v)", res, err)
	}

	// A non-URL source has no page to retitle. The skip must not write the object or the record.
	notURL := idx.m[hash]
	notURL.Kind = entities.SourceKindMD
	idx.m[hash] = notURL
	rawBefore, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read snapshot before the non-URL skip: %v", err)
	}
	titleBefore := steps.titles[hash]
	if res, err = uc.Retitle(ctx, hash, "A source that is not a URL"); err != nil {
		t.Fatalf("non-URL retitle: %v", err)
	}
	if res.Skipped != "not a URL source" {
		t.Errorf("a non-URL source was not skipped with the reason: %+v", res)
	}
	if res.Bytes || res.Shifted != 0 {
		t.Errorf("a non-URL skip wrote the object or shifted references: %+v", res)
	}
	rawAfter, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read snapshot after the non-URL skip: %v", err)
	}
	if rawAfter != rawBefore {
		t.Errorf("a non-URL source's snapshot was rewritten")
	}
	if got := steps.titles[hash]; got != titleBefore {
		t.Errorf("a non-URL source's record title changed to %q, want %q", got, titleBefore)
	}
}

// TestRetitleLeavesAnUnanchorableOutlinePending: when the shifted references no longer hash to the
// nodes' TextHash, the correction still lands in the object and the record, but the old sidecar stays
// and the outline is marked pending. The stale references then resolve to no text, so distill answers
// ErrOutlineStale instead of deriving garbled text.
func TestRetitleLeavesAnUnanchorableOutlinePending(t *testing.T) {
	ctx := context.Background()
	raw := "https://example.com/unanchorable"
	hash := entities.URLHash(raw)
	store := objects.New(t.TempDir())
	if _, err := store.PutAt(hash, ".md", []byte(retitleSnapshotText)); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	idx := newFakeIndex()
	idx.m[hash] = entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "aa/bb/" + hash + ".md", URL: raw, Title: "Short",
		ImportedAt: fixedClock{}.Now(), Meta: `{"url":"` + raw + `"}`,
	}
	one := strings.Index(retitleSnapshotText, "the first part is here")
	nodes := []entities.SourceNode{{
		NodeID: "0.1", Depth: 1, Title: "One",
		TextStart: one, TextEnd: one + len("the first part is here"),
		// A hash that does not describe the slice at this range: the reference is already stale.
		TextHash: sha256Hex("some other text"),
	}}
	trees := tree.New(t.TempDir())
	if err := trees.Write(ctx, hash, nodes); err != nil {
		t.Fatalf("outline: %v", err)
	}
	steps := &fakeSteps{index: idx}
	uc := usecases.Trees{Store: store, Index: idx, Trees: trees, Steps: steps, Clock: fixedClock{}}

	res, err := uc.Retitle(ctx, hash, "A retitled headline that moves the body")
	if err != nil {
		t.Fatalf("retitle: %v", err)
	}
	if !res.Bytes || res.Shifted != 0 {
		t.Fatalf("retitle = %+v, want the object written and no reference accepted", res)
	}

	after, err := readObjectBytes(store, hash, ".md")
	if err != nil {
		t.Fatalf("read retitled snapshot: %v", err)
	}
	if !strings.Contains(after, "title: A retitled headline that moves the body") {
		t.Errorf("the object does not carry the new title:\n%s", after)
	}

	// The sidecar is untouched: the old, unshifted references stay until the rebuild re-anchors them.
	stored, err := trees.Read(ctx, hash)
	if err != nil {
		t.Fatalf("read outline: %v", err)
	}
	if len(stored) != 1 || stored[0].TextStart != one || stored[0].TextEnd != one+len("the first part is here") {
		t.Errorf("the outline sidecar moved: %+v", stored)
	}
	if got := lastState(steps, entities.StepOutline); got != entities.StepPending {
		t.Errorf("the outline step = %q, want %q", got, entities.StepPending)
	}

	node, err := uc.Node(ctx, hash, "0.1")
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	if node.Text != "" {
		t.Errorf("a stale reference resolved to %q, want no text", node.Text)
	}
}

// TestAStaleNodeReferenceYieldsNoText: a range that fits but describes other bytes than the node's
// TextHash is not a part. The text stays empty, which distill reports as ErrOutlineStale.
func TestAStaleNodeReferenceYieldsNoText(t *testing.T) {
	ctx := context.Background()
	raw := "https://example.com/stale"
	hash := entities.URLHash(raw)
	store := objects.New(t.TempDir())
	if _, err := store.PutAt(hash, ".md", []byte(retitleSnapshotText)); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	idx := newFakeIndex()
	idx.m[hash] = entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "aa/bb/" + hash + ".md", URL: raw, Title: "Short",
		ImportedAt: fixedClock{}.Now(), Meta: `{"url":"` + raw + `"}`,
	}
	one := strings.Index(retitleSnapshotText, "the first part is here")
	trees := tree.New(t.TempDir())
	if err := trees.Write(ctx, hash, []entities.SourceNode{{
		NodeID: "0.1", Depth: 1, Title: "One",
		TextStart: one, TextEnd: one + len("the first part is here"),
		TextHash: sha256Hex("some other text"),
	}}); err != nil {
		t.Fatalf("outline: %v", err)
	}
	uc := usecases.Trees{Store: store, Index: idx, Trees: trees, Steps: &fakeSteps{index: idx}, Clock: fixedClock{}}

	node, err := uc.Node(ctx, hash, "0.1")
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	if node.Text != "" {
		t.Errorf("a stale reference resolved to %q, want no text", node.Text)
	}
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func readObjectBytes(store *objects.Store, hash, ext string) (string, error) {
	rc, err := store.Open(hash, ext)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	return string(b), err
}

func snapshotBodyOf(raw string) string {
	if _, after, ok := strings.Cut(raw, "\n---\n"); ok {
		return after
	}
	return raw
}
