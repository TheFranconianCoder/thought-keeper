package entities

import "time"

// ReaderState is the reader's view of the Ask list's activity: the finished answers the reader has
// not opened Ask on yet. It is one record per vault, not per client, so an answer read on one
// client is not unseen on another. A zero value means the batch has not been acknowledged yet; it
// is not "everything is unseen".
type ReaderState struct {
	AsksSeenAt time.Time
}

// ReaderActivation is the answer to a client that became active on the Ask list. Since is the
// watermark before the visit — the baseline the list marks from — and SeenAt is the watermark after
// it. First is true when the vault had none yet: nothing is unseen then, and the first
// acknowledgment initializes the record instead of flagging the whole archive.
type ReaderActivation struct {
	Since  time.Time
	SeenAt time.Time
	First  bool
}
