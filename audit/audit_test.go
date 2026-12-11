package audit

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

var journalFailure = errors.New("journal unavailable")

type failingStore struct { *memory.Store }
type failingView struct { repository.Repository }
func (s failingStore) Transact(ctx context.Context, fn func(repository.Repository) error) error {
	return s.Store.Transact(ctx, func(tx repository.Repository) error { return fn(failingView{tx}) })
}
func (v failingView) Create(ctx context.Context, k repository.GroupKey, rec repository.Record) (repository.Record, error) {
	if k.Scope == journalScope { return repository.Record{}, journalFailure }
	return v.Repository.Create(ctx,k,rec)
}

func TestJournalFailureRollsBackEvenIfIgnored(t *testing.T) {
	ctx := WithActor(context.Background(),"actor")
	base := memory.New()
	r, err := New(failingStore{base}, Config{})
	if err != nil { t.Fatal(err) }
	k := repository.GroupKey{Scope:"global",Group:"payments"}
	err = r.Transact(ctx, func(tx repository.Repository) error {
		_, _ = tx.Create(ctx,k,repository.Record{})
		return nil
	})
	if !errors.Is(err,journalFailure) { t.Fatalf("ignored journal error: %v",err) }
	if _, err := base.Load(ctx,k); !errors.Is(err,repository.ErrNotFound) { t.Fatalf("unlogged write survived: %v",err) }
}

func TestBoundedHistoryAndDelete(t *testing.T) {
	ctx := WithActor(context.Background(),"actor")
	r, err := New(memory.New(),Config{MaxEntries:2, RetainFields:map[string][]string{"payments":{"enabled"}}})
	if err != nil { t.Fatal(err) }
	k := repository.GroupKey{Scope:"global",Group:"payments"}
	rec,err := r.Create(ctx,k,repository.Record{Values:map[string]json.RawMessage{"enabled":json.RawMessage("true"),"secret":json.RawMessage("\"not retained\"")}})
	if err != nil { t.Fatal(err) }
	rec,err = r.CompareAndSwap(ctx,k,rec.Version,rec)
	if err != nil { t.Fatal(err) }
	if err := r.Delete(ctx,k,rec.Version); err != nil { t.Fatal(err) }
	h,err := r.History(ctx,k,0,10)
	if err != nil || len(h)!=2 || h[0].Operation!="delete" || h[0].HasSnapshot || h[1].Version!=rec.Version { t.Fatalf("history: %+v %v",h,err) }
	h,err = r.History(ctx,k,h[0].Version,1)
	if err != nil || len(h)!=1 || h[0].Version!=rec.Version { t.Fatalf("page: %+v %v",h,err) }
	if _,err := r.Retained(ctx,k,1); !errors.Is(err,ErrNoSnapshot) { t.Fatalf("expired entry: %v",err) }
	patch,err := r.Retained(ctx,k,rec.Version)
	if err != nil || len(patch)!=1 || string(patch["enabled"])!="true" { t.Fatalf("snapshot: %v",err) }
}
