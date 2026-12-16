// Package audit decorates a transactional settings repository with a bounded,
// atomic per-group journal. The journal never stores values unless explicitly
// allowlisted. It is not a tamper-proof external compliance archive.
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

const journalScope = "__settings_audit"
const maxJournalBytes = 2 * 1024 * 1024

var (
	ErrInvalidConfig = errors.New("settings audit: invalid configuration")
	ErrActorRequired = errors.New("settings audit: trusted actor required")
	ErrCorrupt = errors.New("settings audit: corrupt journal")
	ErrNoSnapshot = errors.New("settings audit: no retained snapshot for version")
	ErrLimit = errors.New("settings audit: retained entry exceeds journal limit")
	ErrNotification = errors.New("settings audit: post-commit notification failed")
)

// WithActor attaches a trusted application identity, not an unvalidated HTTP
// field. Every audited mutation requires a nonempty actor.
type actorKey struct{}

func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

func actorFrom(ctx context.Context) (string, error) {
	actor, _ := ctx.Value(actorKey{}).(string)
	if strings.TrimSpace(actor) == "" || len(actor) > 128 || !utf8.ValidString(actor) {
		return "", ErrActorRequired
	}
	return actor, nil
}

type Entry struct {
	Scope string `json:"scope"`
	Group string `json:"group"`
	Version uint64 `json:"version"`
	Operation string `json:"operation"`
	Actor string `json:"actor"`
	At time.Time `json:"at"`
	HasSnapshot bool `json:"has_snapshot"`
}

type storedEntry struct {
	Entry
	Fields map[string]json.RawMessage `json:"fields,omitempty"`
}

type journal struct {
	Target repository.GroupKey `json:"target"`
	Entries []storedEntry `json:"entries"`
}

type Config struct {
	// MaxEntries is per group and scope (default 100, maximum 1000).
	// Older entries are evicted by count and a 2 MiB journal byte limit.
	MaxEntries int
	// OutboxCapacity enables durable metadata events, bounded per scope/group.
	// Zero disables new events; a full enabled outbox rejects writes atomically.
	OutboxCapacity int
	// RetainFields lists explicitly approved non-secret wire values by group.
	// Default: metadata only. Never allowlist credentials or sensitive values.
	RetainFields map[string][]string
	// Notify runs synchronously only after the outer transaction commits.
	// Failures never turn a committed mutation into a retryable write failure.
	// Durable replay is through History, not this best-effort callback.
	Notify func(context.Context, Entry) error
	OnNotifyError func(error)
}

type Repository struct {
	source repository.Transactional
	cfg Config
	retain map[string]map[string]bool
}

func New(source repository.Transactional, cfg Config) (*Repository, error) {
	if source == nil {
		return nil, ErrInvalidConfig
	}
	if cfg.MaxEntries == 0 {
		cfg.MaxEntries = 100
	}
	if cfg.MaxEntries < 1 || cfg.MaxEntries > 1000 || cfg.OutboxCapacity < 0 || cfg.OutboxCapacity > 1000 {
		return nil, ErrInvalidConfig
	}
	r := &Repository{source: source, cfg: cfg, retain: make(map[string]map[string]bool)}
	for group, fields := range cfg.RetainFields {
		if group == "" || len(group) > 64 || len(fields) > 256 {
			return nil, ErrInvalidConfig
		}
		set := make(map[string]bool, len(fields))
		for _, name := range fields {
			if name == "" || len(name) > 64 || set[name] {
				return nil, ErrInvalidConfig
			}
			set[name] = true
		}
		r.retain[group] = set
	}
	r.cfg.RetainFields = nil
	return r, nil
}

// CheckRetainedFields is called by typed settings registration to ensure
// explicitly retained fields are known and not marked encrypted.
func (r *Repository) CheckRetainedFields(group string, allowed []string) error {
	safe := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		safe[name] = true
	}
	for name := range r.retain[group] {
		if !safe[name] {
			return ErrInvalidConfig
		}
	}
	return nil
}

func journalKey(k repository.GroupKey) (repository.GroupKey, error) {
	if k.Scope == "" || k.Group == "" || (k.Scope == journalScope || k.Scope == outboxScope) || len(k.Scope) > 512 || len(k.Group) > 64 || !utf8.ValidString(k.Scope) || !utf8.ValidString(k.Group) {
		return repository.GroupKey{}, ErrInvalidConfig
	}
	raw, _ := json.Marshal(k)
	sum := sha256.Sum256(raw)
	return repository.GroupKey{Scope: journalScope, Group: hex.EncodeToString(sum[:])}, nil
}

func loadJournal(ctx context.Context, source repository.Repository, k repository.GroupKey) (repository.GroupKey, repository.Record, journal, error) {
	key, err := journalKey(k)
	if err != nil {
		return key, repository.Record{}, journal{}, err
	}
	rec, err := repository.LoadFresh(ctx, source, key)
	if errors.Is(err, repository.ErrNotFound) {
		return key, repository.Record{}, journal{Target: k}, nil
	}
	if err != nil {
		return key, repository.Record{}, journal{}, err
	}
	var j journal
	raw := rec.Values["journal"]
	if len(raw) > maxJournalBytes || json.Unmarshal(raw, &j) != nil || j.Target != k || len(j.Entries) > 1000 {
		return key, rec, journal{}, ErrCorrupt
	}
	var last uint64
	for _, e := range j.Entries {
		if e.Scope != k.Scope || e.Group != k.Group || e.Version <= last || e.At.IsZero() || e.HasSnapshot != (len(e.Fields) > 0) {
			return key, rec, journal{}, ErrCorrupt
		}
		last = e.Version
	}
	return key, rec, j, nil
}

func (r *Repository) append(ctx context.Context, tx repository.Repository, k repository.GroupKey, operation, actor string, rec repository.Record) (Entry, error) {
	key, previous, j, err := loadJournal(ctx, tx, k)
	if err != nil {
		return Entry{}, err
	}
	if rec.Version == 0 || (len(j.Entries) > 0 && j.Entries[len(j.Entries)-1].Version >= rec.Version) {
		return Entry{}, ErrCorrupt
	}
	fields := make(map[string]json.RawMessage)
	for name := range r.retain[k.Group] {
		if raw, ok := rec.Values[name]; ok {
			fields[name] = append(json.RawMessage(nil), raw...)
		}
	}
	at := rec.UpdatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	e := Entry{Scope: k.Scope, Group: k.Group, Version: rec.Version, Operation: operation, Actor: actor, At: at.UTC(), HasSnapshot: len(fields) > 0}
	j.Entries = append(j.Entries, storedEntry{Entry: e, Fields: fields})
	if extra := len(j.Entries) - r.cfg.MaxEntries; extra > 0 {
		j.Entries = j.Entries[extra:]
	}
	var raw []byte
	for {
		raw, err = json.Marshal(j)
		if err != nil {
			return Entry{}, ErrCorrupt
		}
		if len(raw) <= maxJournalBytes {
			break
		}
		if len(j.Entries) == 1 {
			return Entry{}, ErrLimit
		}
		j.Entries = j.Entries[1:]
	}
	next := previous.Clone()
	next.Values["journal"] = raw
	if previous.Version == 0 {
		_, err = tx.Create(ctx, key, next)
	} else {
		_, err = tx.CompareAndSwap(ctx, key, previous.Version, next)
	}
	return e, err
}

func (r *Repository) Load(ctx context.Context, k repository.GroupKey) (repository.Record, error) {
	if _, err := journalKey(k); err != nil {
		return repository.Record{}, err
	}
	return r.source.Load(ctx, k)
}

func (r *Repository) LoadFresh(ctx context.Context, k repository.GroupKey) (repository.Record, error) {
	if _, err := journalKey(k); err != nil {
		return repository.Record{}, err
	}
	return repository.LoadFresh(ctx, r.source, k)
}

// History returns newest-first metadata only. Before is exclusive; zero
// selects the newest page. Authorization is the application's responsibility.
func (r *Repository) History(ctx context.Context, k repository.GroupKey, before uint64, limit int) ([]Entry, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidConfig
	}
	_, _, j, err := loadJournal(ctx, r.source, k)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, limit)
	for i := len(j.Entries)-1; i >= 0 && len(out) < limit; i-- {
		e := j.Entries[i].Entry
		if before == 0 || e.Version < before {
			out = append(out, e)
		}
	}
	return out, nil
}

// Retained returns an independent, explicitly retained non-secret patch for
// one version. It never returns a whole raw record or lock metadata.
func (r *Repository) Retained(ctx context.Context, k repository.GroupKey, version uint64) (map[string]json.RawMessage, error) {
	_, _, j, err := loadJournal(ctx, r.source, k)
	if err != nil {
		return nil, err
	}
	for _, e := range j.Entries {
		if e.Version != version || !e.HasSnapshot {
			continue
		}
		out := make(map[string]json.RawMessage, len(e.Fields))
		for name, raw := range e.Fields {
			// A changed retention policy may revoke historical field access.
			if r.retain[k.Group][name] {
				out[name] = append(json.RawMessage(nil), raw...)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, ErrNoSnapshot
}

type view struct {
	mu sync.Mutex
	r *Repository
	tx repository.Repository
	failed error
	events []Entry
}

func (v *view) Load(ctx context.Context, k repository.GroupKey) (repository.Record, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := journalKey(k); err != nil {
		return repository.Record{}, err
	}
	return repository.LoadFresh(ctx, v.tx, k)
}

func (v *view) mutate(ctx context.Context, k repository.GroupKey, operation string, fn func() (repository.Record, error)) (repository.Record, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.failed != nil {
		return repository.Record{}, v.failed
	}
	_, err := journalKey(k)
	var actor string
	if err == nil {
		actor, err = actorFrom(ctx)
	}
	if err != nil {
		v.failed = err
		return repository.Record{}, err
	}
	rec, err := fn()
	if err == nil {
		var event Entry
		event, err = v.r.append(ctx, v.tx, k, operation, actor, rec)
		if err == nil && v.r.cfg.OutboxCapacity > 0 {
			err = v.r.enqueue(ctx, v.tx, k, event)
		}
		if err == nil {
			v.events = append(v.events, event)
		}
	}
	if err != nil {
		v.failed = err
		return repository.Record{}, err
	}
	return rec, nil
}

func (v *view) Create(ctx context.Context, k repository.GroupKey, rec repository.Record) (repository.Record, error) {
	return v.mutate(ctx, k, "create", func() (repository.Record, error) { return v.tx.Create(ctx, k, rec) })
}

func (v *view) CompareAndSwap(ctx context.Context, k repository.GroupKey, version uint64, rec repository.Record) (repository.Record, error) {
	return v.mutate(ctx, k, "update", func() (repository.Record, error) { return v.tx.CompareAndSwap(ctx, k, version, rec) })
}

func (v *view) Delete(ctx context.Context, k repository.GroupKey, version uint64) error {
	_, err := v.mutate(ctx, k, "delete", func() (repository.Record, error) {
		if version == 0 || version >= math.MaxInt64 {
			return repository.Record{}, repository.ErrVersionConflict
		}
		if err := v.tx.Delete(ctx, k, version); err != nil {
			return repository.Record{}, err
		}
		return repository.Record{Version: version+1, UpdatedAt: time.Now().UTC()}, nil
	})
	return err
}

// Transact wraps the entire source transaction. Even if a callback ignores an
// audit write error, the outer transaction is poisoned and rolls back.
// Concurrent calls on the view are serialized. Join all workers before
// returning from fn and never retain the view after the callback returns.
func (r *Repository) Transact(ctx context.Context, fn func(repository.Repository) error) error {
	if fn == nil {
		return ErrInvalidConfig
	}
	var events []Entry
	err := r.source.Transact(ctx, func(tx repository.Repository) error {
		v := &view{r: r, tx: tx}
		if err := fn(v); err != nil {
			return err
		}
		if v.failed != nil {
			return v.failed
		}
		events = append(events, v.events...)
		return nil
	})
	if err != nil {
		return err
	}
	for _, event := range events {
		r.notify(ctx, event)
	}
	return nil
}

func (r *Repository) notify(ctx context.Context, e Entry) {
	if r.cfg.Notify == nil {
		return
	}
	var err error
	func() {
		defer func() {
			if recover() != nil {
				err = ErrNotification
			}
		}()
		err = r.cfg.Notify(ctx, e)
	}()
	if err != nil && r.cfg.OnNotifyError != nil {
		func() {
			defer func() { _ = recover() }()
			r.cfg.OnNotifyError(ErrNotification)
		}()
	}
}

func (r *Repository) Create(ctx context.Context, k repository.GroupKey, rec repository.Record) (repository.Record, error) {
	var out repository.Record
	err := r.Transact(ctx, func(tx repository.Repository) error {
		var err error
		out, err = tx.Create(ctx, k, rec)
		return err
	})
	if err != nil {
		return repository.Record{}, err
	}
	return out, nil
}

func (r *Repository) CompareAndSwap(ctx context.Context, k repository.GroupKey, version uint64, rec repository.Record) (repository.Record, error) {
	var out repository.Record
	err := r.Transact(ctx, func(tx repository.Repository) error {
		var err error
		out, err = tx.CompareAndSwap(ctx, k, version, rec)
		return err
	})
	if err != nil {
		return repository.Record{}, err
	}
	return out, nil
}

func (r *Repository) Delete(ctx context.Context, k repository.GroupKey, version uint64) error {
	return r.Transact(ctx, func(tx repository.Repository) error { return tx.Delete(ctx, k, version) })
}

var _ repository.Transactional = (*Repository)(nil)
var _ repository.FreshReader = (*Repository)(nil)
