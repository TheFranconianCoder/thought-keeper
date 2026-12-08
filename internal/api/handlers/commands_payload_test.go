package handlers

import (
	"encoding/json"
	"testing"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/partialentities"
	"github.com/oklog/ulid/v2"
)

// TestCommandPayloadCarriesActivity: the assistant banner names the window the command was read
// with, so the criteria's activity must survive the wire. Without it every chip reads "added",
// even when the reader asked for what was updated.
func TestCommandPayloadCarriesActivity(t *testing.T) {
	c := partialentities.PartialCommand{
		ID:       ulid.Make(),
		Lens:     "sources",
		Criteria: partialentities.PartialCommandCriteria{Activity: "updated"},
	}
	got := commandPayload(c, false)
	if got.Criteria.Activity != "updated" {
		t.Fatalf("criteria.activity = %q, want %q", got.Criteria.Activity, "updated")
	}
	raw, err := json.Marshal(got.Criteria)
	if err != nil {
		t.Fatalf("marshal criteria: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal criteria: %v", err)
	}
	if wire["activity"] != "updated" {
		t.Fatalf("wire activity = %v, want %q", wire["activity"], "updated")
	}
}
