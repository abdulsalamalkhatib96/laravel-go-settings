package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

const outboxScope = "__settings_outbox"

var ErrOutboxFull = errors.New("settings audit: outbox capacity exhausted")

// Event contains only audit metadata, never setting values. ID is stable
// for the target group and version, including after a failed publication.
type Event struct {
	ID    string `json:"id"`
	Entry Entry  `json:"entry"`
}

type outbox struct {
	Target repository.GroupKey `json:"target"`
	Events []Event             `json:"events"`
}

func eventID(k repository.GroupKey, version uint64) string {
	raw, _ := json.Marshal(struct {
		Target  repository.GroupKey
		Version uint64
	}{k, version})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func loadOutbox(ctx context.Context, source repository.Repository, k repository.GroupKey) (repository.GroupKey, repository.Record, outbox, error) {
	key, err := journalKey(k)
	if err != nil {
		return key, repository.Record{}, outbox{}, err
	}
	key.Scope = outboxScope
	rec, err := repository.LoadFresh(ctx, source, key)
	if errors.Is(err, repository.ErrNotFound) {
		return key, repository.Record{}, outbox{Target: k}, nil
	}
	if err != nil {
		return key, repository.Record{}, outbox{}, err
	}
	box, err := decodeOutbox(rec.Values["outbox"])
	if err != nil || box.Target != k {
		return key, rec, outbox{}, ErrCorrupt
	}
	return key, rec, box, nil
}

func decodeOutbox(raw json.RawMessage) (outbox, error) {
	var box outbox
	if len(raw) > maxJournalBytes || json.Unmarshal(raw, &box) != nil || box.Events == nil || len(box.Events) > 1000 {
		return outbox{}, ErrCorrupt
	}
	k := box.Target
	var last uint64
	for _, event := range box.Events {
		e := event.Entry
		if event.ID != eventID(k, e.Version) || e.Scope != k.Scope || e.Group != k.Group || e.Version <= last || e.At.IsZero() {
			return outbox{}, ErrCorrupt
		}
		last = e.Version
	}
	return box, nil
}

func saveOutbox(ctx context.Context, tx repository.Repository, key repository.GroupKey, rec repository.Record, box outbox) error {
	raw, err := json.Marshal(box)
	if err != nil {
		return ErrCorrupt
	}
	if len(raw) > maxJournalBytes {
		return ErrOutboxFull
	}
	next := rec.Clone()
	next.Values["outbox"] = raw
	if rec.Version == 0 {
		_, err = tx.Create(ctx, key, next)
	} else {
		_, err = tx.CompareAndSwap(ctx, key, rec.Version, next)
	}
	return err
}

func (r *Repository) enqueue(ctx context.Context, tx repository.Repository, k repository.GroupKey, entry Entry) error {
	key, rec, box, err := loadOutbox(ctx, tx, k)
	if err != nil {
		return err
	}
	if len(box.Events) >= r.cfg.OutboxCapacity {
		return ErrOutboxFull
	}
	if n := len(box.Events); n > 0 && box.Events[n-1].Entry.Version >= entry.Version {
		return ErrCorrupt
	}
	box.Events = append(box.Events, Event{ID: eventID(k, entry.Version), Entry: entry})
	return saveOutbox(ctx, tx, key, rec, box)
}

// PendingEvents returns at most limit oldest pending events for one trusted
// scope/group. This is a system-worker API, not a public tenant endpoint.
// Events are independent of audit retention and can be read after disabling
// future enqueueing. Multiple workers may receive the same event.
func (r *Repository) PendingEvents(ctx context.Context, k repository.GroupKey, limit int) ([]Event, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidConfig
	}
	_, _, box, err := loadOutbox(ctx, r.source, k)
	if err != nil {
		return nil, err
	}
	n := min(limit, len(box.Events))
	result := make([]Event, n)
	copy(result, box.Events[:n])
	return result, nil
}

// MarkDelivered removes one event only after the destination acknowledges it.
// Repeated acknowledgements are harmless. It does not require a mutation
// actor because it does not change the underlying settings.
func (r *Repository) MarkDelivered(ctx context.Context, k repository.GroupKey, id string) error {
	if len(id) != 64 {
		return ErrInvalidConfig
	}
	if _, err := hex.DecodeString(id); err != nil {
		return ErrInvalidConfig
	}
	return r.source.Transact(ctx, func(tx repository.Repository) error {
		key, rec, box, err := loadOutbox(ctx, tx, k)
		if err != nil {
			return err
		}
		for i, event := range box.Events {
			if event.ID == id {
				box.Events = append(box.Events[:i], box.Events[i+1:]...)
				return saveOutbox(ctx, tx, key, rec, box)
			}
		}
		return nil
	})
}

// PublishPending publishes outside the transaction and acknowledges only
// success. A crash or ambiguous acknowledgement can cause duplicates; the
// destination must deduplicate by Event.ID. No callback is retried here.
func (r *Repository) PublishPending(ctx context.Context, k repository.GroupKey, limit int, publish func(context.Context, Event) error) (int, error) {
	if publish == nil {
		return 0, ErrInvalidConfig
	}
	events, err := r.PendingEvents(ctx, k, limit)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		if err := publish(ctx, event); err != nil {
			return count, err
		}
		if err := r.MarkDelivered(ctx, k, event.ID); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}
