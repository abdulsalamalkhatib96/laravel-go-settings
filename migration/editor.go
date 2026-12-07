package migration

import(
	"context"
	"encoding/json"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
)

// Ref points to an explicit settings group. No implicit scope fallback is used.
type Ref struct{ Scope scope.Scope; Group string }
func(r Ref) key()(repository.GroupKey,error){
	if !namePattern.MatchString(r.Group){return repository.GroupKey{},ErrInvalidOperation}
	s,err:=r.Scope.Key();return repository.GroupKey{Scope:s,Group:r.Group},err
}

// Field identifies the exact storage identity of a setting.
type Field struct{ Ref Ref; Name string }
func(f Field) key()(repository.GroupKey,error){
	if !namePattern.MatchString(f.Name){return repository.GroupKey{},ErrInvalidOperation}
	return f.Ref.key()
}

// Codec is explicit because persisted JSON may be an encrypted envelope.
// Use Plain for unencrypted fields and Encrypted for encrypted fields. The
// runner never guesses whether an arbitrary JSON object is encrypted.
type Codec interface{
	Decode(Field,json.RawMessage)(json.RawMessage,error)
	Encode(Field,json.RawMessage)(json.RawMessage,error)
}
type Plain struct{}
func(Plain) Decode(_ Field,b json.RawMessage)(json.RawMessage,error){return validJSON(b)}
func(Plain) Encode(_ Field,b json.RawMessage)(json.RawMessage,error){return validJSON(b)}

type Encrypted struct{ Encrypter encryption.Encrypter }
func fieldAAD(f Field)([]byte,error){
	k,err:=f.key();if err!=nil{return nil,err}
	return json.Marshal([]string{"settings/v1",k.Scope,k.Group,f.Name})
}
func(e Encrypted) Decode(f Field,b json.RawMessage)(json.RawMessage,error){
	if e.Encrypter==nil{return nil,encryption.ErrEncryptionFailed}
	aad,err:=fieldAAD(f);if err!=nil{return nil,err}
	out,err:=e.Encrypter.Open(b,aad);if err!=nil{return nil,encryption.ErrEncryptionFailed}
	return validJSON(out)
}
func(e Encrypted) Encode(f Field,b json.RawMessage)(json.RawMessage,error){
	if e.Encrypter==nil{return nil,encryption.ErrEncryptionFailed}
	if !json.Valid(b){return nil,ErrInvalidOperation}
	aad,err:=fieldAAD(f);if err!=nil{return nil,err}
	out,err:=e.Encrypter.Seal(b,aad);if err!=nil{return nil,encryption.ErrEncryptionFailed}
	return validJSON(out)
}
func validJSON(b json.RawMessage)(json.RawMessage,error){
	if !json.Valid(b){return nil,ErrInvalidOperation}
	return append(json.RawMessage(nil),b...),nil
}

// Editor is transaction-scoped. Do not retain it or use it concurrently.
type Editor struct{repo repository.Repository}
func(e *Editor) CreateGroup(ctx context.Context,ref Ref)error{
	k,err:=ref.key();if err!=nil{return err}
	_,err=e.repo.Create(ctx,k,repository.Record{});return err
}
func(e *Editor) DropGroup(ctx context.Context,ref Ref)error{
	k,err:=ref.key();if err!=nil{return err}
	r,err:=e.repo.Load(ctx,k);if err!=nil{return err}
	for _,locked:=range r.Locked{if locked{return ErrLocked}}
	return e.repo.Delete(ctx,k,r.Version)
}
func(e *Editor) read(ctx context.Context,f Field)(repository.GroupKey,repository.Record,error){
	k,err:=f.key();if err!=nil{return k,repository.Record{},err}
	r,err:=e.repo.Load(ctx,k);return k,r,err
}
func(e *Editor) Add(ctx context.Context,f Field,value json.RawMessage,codec Codec)error{
	if codec==nil{return ErrInvalidOperation}
	k,r,err:=e.read(ctx,f);if err!=nil{return err}
	if _,ok:=r.Values[f.Name];ok{return ErrDestinationExists}
	if r.Locked[f.Name]{return ErrLocked}
	b,err:=codec.Encode(f,value);if err!=nil{return err}
	if !json.Valid(b){return ErrInvalidOperation}
	r=r.Clone();r.Values[f.Name]=b
	_,err=e.repo.CompareAndSwap(ctx,k,r.Version,r);return err
}
func(e *Editor) Delete(ctx context.Context,f Field)error{
	k,r,err:=e.read(ctx,f);if err!=nil{return err}
	if _,ok:=r.Values[f.Name];!ok{return repository.ErrNotFound}
	if r.Locked[f.Name]{return ErrLocked}
	r=r.Clone();delete(r.Values,f.Name);delete(r.Locked,f.Name)
	_,err=e.repo.CompareAndSwap(ctx,k,r.Version,r);return err
}
type TransformFunc func(json.RawMessage)(json.RawMessage,error)
func(e *Editor) Transform(ctx context.Context,f Field,source,destination Codec,fn TransformFunc)error{
	if source==nil||destination==nil||fn==nil{return ErrInvalidOperation}
	k,r,err:=e.read(ctx,f);if err!=nil{return err}
	v,ok:=r.Values[f.Name];if !ok{return repository.ErrNotFound}
	if r.Locked[f.Name]{return ErrLocked}
	p,err:=source.Decode(f,v);if err!=nil{return err}
	p,err=fn(p);if err!=nil{return err}
	b,err:=destination.Encode(f,p);if err!=nil{return err}
	if !json.Valid(b){return ErrInvalidOperation}
	r=r.Clone();r.Values[f.Name]=b
	_,err=e.repo.CompareAndSwap(ctx,k,r.Version,r);return err
}
func(e *Editor) Copy(ctx context.Context,from,to Field,source,destination Codec)error{
	return e.transfer(ctx,from,to,source,destination,false)
}
func(e *Editor) Move(ctx context.Context,from,to Field,source,destination Codec)error{
	return e.transfer(ctx,from,to,source,destination,true)
}
func(e *Editor) Rename(ctx context.Context,from Field,newName string,codec Codec)error{
	return e.Move(ctx,from,Field{Ref:from.Ref,Name:newName},codec,codec)
}
func(e *Editor) transfer(ctx context.Context,from,to Field,source,destination Codec,move bool)error{
	if source==nil||destination==nil{return ErrInvalidOperation}
	fk,fr,err:=e.read(ctx,from);if err!=nil{return err}
	tk,err:=to.key();if err!=nil{return err}
	if fk==tk&&from.Name==to.Name{return ErrInvalidOperation}
	raw,ok:=fr.Values[from.Name];if !ok{return repository.ErrNotFound}
	if move&&fr.Locked[from.Name]{return ErrLocked}
	tr:=fr
	if fk!=tk{tr,err=e.repo.Load(ctx,tk);if err!=nil{return err}}
	if _,ok:=tr.Values[to.Name];ok{return ErrDestinationExists}
	if tr.Locked[to.Name]{return ErrLocked}
	p,err:=source.Decode(from,raw);if err!=nil{return err}
	b,err:=destination.Encode(to,p);if err!=nil{return err}
	if !json.Valid(b){return ErrInvalidOperation}
	tr=tr.Clone();tr.Values[to.Name]=b
	// A copied locked source remains locked at the destination.
	if fr.Locked[from.Name]{tr.Locked[to.Name]=true}
	if fk==tk{
		if move{delete(tr.Values,from.Name);delete(tr.Locked,from.Name)}
		_,err=e.repo.CompareAndSwap(ctx,tk,tr.Version,tr);return err
	}
	if _,err=e.repo.CompareAndSwap(ctx,tk,tr.Version,tr);err!=nil{return err}
	if !move{return nil}
	fr=fr.Clone();delete(fr.Values,from.Name);delete(fr.Locked,from.Name)
	_,err=e.repo.CompareAndSwap(ctx,fk,fr.Version,fr);return err
}

// RenameGroup requires an explicit codec for every existing field, so encrypted
// fields can be authenticated and rebound to their new storage identity.
func(e *Editor) RenameGroup(ctx context.Context,from,to Ref,codecs map[string]Codec)error{
	fk,err:=from.key();if err!=nil{return err}
	tk,err:=to.key();if err!=nil{return err}
	if fk==tk{return ErrInvalidOperation}
	r,err:=e.repo.Load(ctx,fk);if err!=nil{return err}
	for _,locked:=range r.Locked{if locked{return ErrLocked}}
	if len(codecs)!=len(r.Values){return ErrInvalidOperation}
	next:=repository.Record{Values:map[string]json.RawMessage{}}
	for name,v:=range r.Values{
		codec:=codecs[name];if codec==nil{return ErrInvalidOperation}
		f:=Field{from,name};t:=Field{to,name}
		p,err:=codec.Decode(f,v);if err!=nil{return err}
		b,err:=codec.Encode(t,p);if err!=nil{return err}
		if !json.Valid(b){return ErrInvalidOperation};next.Values[name]=b
	}
	if _,err=e.repo.Create(ctx,tk,next);err!=nil{
		if errors.Is(err,repository.ErrVersionConflict){return ErrDestinationExists};return err
	}
	return e.repo.Delete(ctx,fk,r.Version)
}
