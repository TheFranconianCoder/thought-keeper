package app

import (
	"testing"
	"time"
)

// TestRepairStateIsReported: the start marks the rebuild before the server accepts its first
// request, reports the phase it is in, and clears it when the vault accepts writes again. The API's
// read-only window is built on exactly these three answers.
func TestRepairStateIsReported(t *testing.T) {
	a := &App{}
	if a.Repairing() {
		t.Fatal("a fresh app reports a rebuild")
	}
	if a.repairStatus() != nil {
		t.Fatal("a fresh app reports a repair status")
	}

	a.beginRepair()
	if !a.Repairing() {
		t.Fatal("beginRepair did not mark the rebuild")
	}
	if st := a.repairStatus(); st == nil || !st.Active || st.Phase != "sources" {
		t.Fatalf("repair status = %+v, want an active sources phase", st)
	}

	a.RepairProgress("claims", 120, 238_113)
	st := a.repairStatus()
	if st == nil || st.Phase != "claims" || st.Done != 120 || st.Total != 238_113 {
		t.Fatalf("repair status = %+v, want claims 120/238113", st)
	}

	a.endRepair()
	if a.Repairing() || a.repairStatus() != nil {
		t.Fatal("endRepair left the rebuild active")
	}
}

// TestRepairProgressOnlyResetsOnRealProgress: a heartbeat at the same count must not keep a hung
// pass alive. Only the phase moving or done rising counts as work completed.
func TestRepairProgressOnlyResetsOnRealProgress(t *testing.T) {
	a := &App{}
	a.beginRepair()
	a.RepairProgress("claims", 100, 1000)
	first := a.repairLast

	time.Sleep(time.Millisecond)
	a.RepairProgress("claims", 100, 1000)
	if !a.repairLast.Equal(first) {
		t.Fatal("a repeated count reset the stall timer")
	}

	a.RepairProgress("claims", 101, 1000)
	if !a.repairLast.After(first) {
		t.Fatal("a higher count did not reset the stall timer")
	}
}

// TestRepairStallWatchesTheWholeWindow: an old last-progress instant trips the watchdog; a real
// progress report clears it again.
func TestRepairStallWatchesTheWholeWindow(t *testing.T) {
	a := &App{}
	a.beginRepair()
	a.repairLast = time.Now().Add(-repairStallTimeout - time.Second)
	if !a.repairStalled() {
		t.Fatal("a stalled repair was not detected")
	}
	a.RepairProgress("claims", 1, 10)
	if a.repairStalled() {
		t.Fatal("a progress report did not clear the stall")
	}
}
