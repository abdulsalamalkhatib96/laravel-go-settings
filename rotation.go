package settings

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

var ErrRotationUnsupported=errors.New("settings: encryption rotation unsupported")

type RotationResult struct {
	Scanned int
	Rotated int
	Version uint64
	Missing bool
}
type RotationTarget struct {
	Scope scope.Scope
}
type BulkRotationResult struct {
	Index int
	Result RotationResult
	Err error
}

// Rotate rewraps only existing encrypted fields defined in d, in one CAS.
// It preserves locks, unknown fields, absent fields, and the underlying JSON
// plaintext exactly. A failure commits nothing to this group. Conflicts are
// surfaced, not retried silently. Retrying with the same active key is safe.
func Rotate[T any](ctx context.Context,m *Manager,d *Definition[T],opts ...Option)(RotationResult,error){
	k,err:=key(ctx,m,d,opts);if err!=nil{return RotationResult{},err}
	rotator,ok:=m.encrypter.(encryption.Rotator)
	if !ok{return RotationResult{},ErrRotationUnsupported}
	rec,err:=repository.LoadFresh(ctx,m.repo,k)
	if errors.Is(err,repository.ErrNotFound){return RotationResult{Missing:true},nil}
	if err!=nil{return RotationResult{},err}
	out:=RotationResult{Version:rec.Version}
	next:=rec.Clone()
	changed:=0
	for _,f:=range d.fields{
		if !f.encrypted{continue}
		b,ok:=rec.Values[f.name];if !ok{continue}
		if err:=ctx.Err();err!=nil{return out,err}
		out.Scanned++
		p,replaced,err:=rotator.Rewrap(b,aad(k,f.name))
		if err!=nil||!json.Valid(p){return out,ErrEncryptionFailed}
		if replaced{next.Values[f.name]=p;changed++}
	}
	if changed==0{return out,nil}
	next,err=m.repo.CompareAndSwap(ctx,k,rec.Version,next)
	if err!=nil{return out,err}
	out.Rotated=changed;out.Version=next.Version
	return out,nil
}

// RotateBulk processes explicitly enumerated scopes sequentially. Each group is
// atomic, but the batch is not. The result contains one entry per attempted
// target; errors are sanitized. Retry failed targets after resolving their cause.
func RotateBulk[T any](ctx context.Context,m *Manager,d *Definition[T],targets []RotationTarget)[]BulkRotationResult{
	out:=make([]BulkRotationResult,0,len(targets))
	for i,t:=range targets{
		if ctx.Err()!=nil{break}
		r,err:=Rotate(ctx,m,d,WithScope(t.Scope))
		if err!=nil{
			switch {
			case errors.Is(err,ErrVersionConflict):err=ErrVersionConflict
			case errors.Is(err,ErrEncryptionFailed):err=ErrEncryptionFailed
			case errors.Is(err,ErrRotationUnsupported):err=ErrRotationUnsupported
			case errors.Is(err,ErrUnknownScope):err=ErrUnknownScope
			case errors.Is(err,ErrUnregistered):err=ErrUnregistered
			case errors.Is(err,context.Canceled):err=context.Canceled
			case errors.Is(err,context.DeadlineExceeded):err=context.DeadlineExceeded
			default:err=ErrRepositoryUnavailable
			}
		}
		out=append(out,BulkRotationResult{Index:i,Result:r,Err:err})
	}
	return out
}

type KeyUsage struct{KeyID string;Count int}

// InspectKeyUsage authenticates each known encrypted value at its exact AAD.
// It reports only key IDs and counts, never secret material. It cannot prove
// global retirement safety: the caller must enumerate every scope and schema.
func InspectKeyUsage[T any](ctx context.Context,m *Manager,d *Definition[T],opts ...Option)([]KeyUsage,error){
	k,err:=key(ctx,m,d,opts);if err!=nil{return nil,err}
	rotator,ok:=m.encrypter.(encryption.Rotator);if !ok{return nil,ErrRotationUnsupported}
	rec,err:=repository.LoadFresh(ctx,m.repo,k)
	if errors.Is(err,repository.ErrNotFound){return []KeyUsage{},nil}
	if err!=nil{return nil,err}
	counts:=map[string]int{}
	for _,f:=range d.fields{
		if !f.encrypted{continue}
		if err:=ctx.Err();err!=nil{return nil,err}
		b,ok:=rec.Values[f.name];if !ok{continue}
		id,err:=rotator.AuthenticatedKeyID(b,aad(k,f.name));if err!=nil{return nil,ErrEncryptionFailed}
		counts[id]++
	}
	out:=make([]KeyUsage,0,len(counts))
	for id,n:=range counts{out=append(out,KeyUsage{id,n})}
	sort.Slice(out,func(i,j int)bool{return out[i].KeyID<out[j].KeyID})
	return out,nil
}
