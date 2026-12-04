package usecases

import (
	"strings"
	"testing"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// TestRetitleSnapshotMovesOnlyTheTitleLine: the frontmatter's title line is replaced and everything
// else is copied byte for byte, so the readable body — the baseline of the derivation — cannot move.
func TestRetitleSnapshotMovesOnlyTheTitleLine(t *testing.T) {
	old := "---\nurl: https://example.com/x\nfetched_at: 2026-01-01T00:00:00Z\nhttp_status: 200\ntitle: Short\n---\n\n# Body\n\nThe text stays.\n"

	for _, title := range []string{
		"A much longer title that pushes the body far to the right",
		"Tiny",
	} {
		next, delta, ok := retitleSnapshot([]byte(old), title)
		if !ok {
			t.Fatalf("a snapshot with frontmatter was not retitled")
		}
		if delta != len(next)-len(old) {
			t.Errorf("delta = %d, want %d", delta, len(next)-len(old))
		}
		if got := string(snapshotBody(next)); got != string(snapshotBody([]byte(old))) {
			t.Errorf("the body moved under a retitle:\n%s", got)
		}
		if !strings.Contains(string(next), "title: "+snapshotTitle(title)+"\n") {
			t.Errorf("the title line is not the new one:\n%s", next)
		}
		if strings.Count(string(next), "\n---\n") != 1 {
			t.Errorf("the retitle broke the frontmatter:\n%s", next)
		}
	}
}

// TestRetitleSnapshotWithoutFrontmatter: a snapshot without frontmatter is not rewritten; the record
// still carries the title.
func TestRetitleSnapshotWithoutFrontmatter(t *testing.T) {
	raw := []byte("# Just a body\n")
	next, delta, ok := retitleSnapshot(raw, "A title")
	if ok || delta != 0 || string(next) != string(raw) {
		t.Fatalf("a snapshot without frontmatter was rewritten (ok=%v delta=%d)", ok, delta)
	}
}

// TestShiftRefsMovesEveryTextRange: every text-bearing node moves by the SAME delta, and a range that
// would fall outside the bytes is refused.
func TestShiftRefsMovesEveryTextRange(t *testing.T) {
	nodes := []entities.SourceNode{
		{NodeID: "0", TextStart: 0, TextEnd: 0}, // grouping heading: no range
		{NodeID: "0.1", TextStart: 10, TextEnd: 20, TextHash: "a"},
		{NodeID: "0.2", TextStart: 30, TextEnd: 42, TextHash: "b"},
	}
	moved, ok := shiftRefs(nodes, 5, 100)
	if !ok || moved != 2 {
		t.Fatalf("shiftRefs = %d/%v, want 2 references", moved, ok)
	}
	if nodes[1].TextStart != 15 || nodes[1].TextEnd != 25 || nodes[2].TextStart != 35 || nodes[2].TextEnd != 47 {
		t.Errorf("references did not shift by the delta: %+v", nodes)
	}
	if nodes[0].TextStart != 0 || nodes[0].TextEnd != 0 {
		t.Errorf("a node without a range was shifted: %+v", nodes[0])
	}

	// A negative delta that would leave the object is refused, not clamped.
	if _, ok := shiftRefs([]entities.SourceNode{{TextStart: 2, TextEnd: 8}}, -3, 100); ok {
		t.Error("a range before the start of the object was accepted")
	}
	if _, ok := shiftRefs([]entities.SourceNode{{TextStart: 10, TextEnd: 99}}, 5, 100); ok {
		t.Error("a range past the end of the object was accepted")
	}
}

// TestSnapshotTitleStaysOneLine: a title with a line break must never split the frontmatter.
func TestSnapshotTitleStaysOneLine(t *testing.T) {
	if got := snapshotTitle("A title\nwith a break\tand spaces"); got != "A title with a break and spaces" {
		t.Errorf("snapshotTitle = %q", got)
	}
}
