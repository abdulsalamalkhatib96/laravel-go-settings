// Package sqlstore implements durable, atomic settings aggregates over database/sql.
package sqlstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

type Dialect string

const (
	MySQL Dialect = "mysql"
	PostgreSQL Dialect = "postgres"
	SQLite Dialect = "sqlite"
)

type Store struct {
	db executor
	root *sql.DB
	dialect Dialect
}

var _ repository.Repository = (*Store)(nil)

func New(db *sql.DB, dialect Dialect) (*Store, error) {
	if db == nil { return nil, errors.New("settings: nil database") }
	switch dialect {
	case MySQL, PostgreSQL, SQLite:
		return &Store{db:db,root:db,dialect:dialect},nil
	default:
		return nil, errors.New("settings: unsupported SQL dialect")
	}
}

// Migrate creates the initial storage schema. Run during deployment, not on every request.
// The primary key is a SHA-256 of the canonical (scope, group) tuple, avoiding collation
// differences and index length limits. The logical identity is verified on every read.
func (s *Store) Migrate(ctx context.Context) error {
	payloadType := "TEXT"
	if s.dialect == MySQL { payloadType = "LONGTEXT" }
	_,err := s.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS settings_groups ("+
		"id CHAR(64) PRIMARY KEY, scope_key VARCHAR(512) NOT NULL, group_name VARCHAR(64) NOT NULL, "+
		"version BIGINT NOT NULL, deleted SMALLINT NOT NULL, payload "+payloadType+" NOT NULL)")
	return err
}

func identity(k repository.GroupKey) (string,error) {
	if k.Scope=="" || len(k.Scope)>512 || k.Group=="" || len(k.Group)>64 { return "",repository.ErrInvalidRecord }
	b,err:=json.Marshal([]string{k.Scope,k.Group});if err!=nil{return "",err}
	h:=sha256.Sum256(b);return hex.EncodeToString(h[:]),nil
}

func (s *Store) query(q string) string {
	if s.dialect!=PostgreSQL{return q}
	var b strings.Builder
	n:=0
	for _,c:=range q {
		if c=='?' { n++;fmt.Fprintf(&b,"$%d",n) } else { b.WriteRune(c) }
	}
	return b.String()
}

type row struct { record repository.Record; deleted bool }

func(s *Store) read(ctx context.Context,k repository.GroupKey)(row,error){
	id,err:=identity(k);if err!=nil{return row{},err}
	var scope,group,payload string
	var v int64
	var deleted int
	err=s.db.QueryRowContext(ctx,s.query("SELECT scope_key,group_name,version,deleted,payload FROM settings_groups WHERE id=?"),id).Scan(&scope,&group,&v,&deleted,&payload)
	if errors.Is(err,sql.ErrNoRows){return row{},repository.ErrNotFound}
	if err!=nil{return row{},err}
	if scope!=k.Scope||group!=k.Group||v<=0||(deleted!=0&&deleted!=1){return row{},repository.ErrInvalidRecord}
	if deleted==1{return row{record:repository.Record{Version:uint64(v)},deleted:true},nil}
	var r repository.Record
	if json.Unmarshal([]byte(payload),&r)!=nil||r.Version!=uint64(v){return row{},repository.ErrInvalidRecord}
	return row{record:r.Clone()},nil
}

func(s *Store) Load(ctx context.Context,k repository.GroupKey)(repository.Record,error){
	r,err:=s.read(ctx,k);if err!=nil{return repository.Record{},err}
	if r.deleted{return repository.Record{},repository.ErrNotFound}
	return r.record,nil
}

func(s *Store) Create(ctx context.Context,k repository.GroupKey,r repository.Record)(repository.Record,error){
	id,err:=identity(k);if err!=nil{return repository.Record{},err}
	old,err:=s.read(ctx,k)
	if err==nil {
		if !old.deleted{return repository.Record{},repository.ErrVersionConflict}
		return s.replace(ctx,k,old.record.Version,r,true,false)
	}
	if !errors.Is(err,repository.ErrNotFound){return repository.Record{},err}
	next,err:=repository.Next(r,0);if err!=nil{return repository.Record{},err}
	b,err:=json.Marshal(next);if err!=nil{return repository.Record{},repository.ErrInvalidRecord}
	_,err=s.db.ExecContext(ctx,s.query("INSERT INTO settings_groups (id,scope_key,group_name,version,deleted,payload) VALUES (?,?,?,?,?,?)"),id,k.Scope,k.Group,int64(next.Version),0,string(b))
	if err!=nil {
		// Distinguish concurrent insert from unrelated database failure. A write with
		// an uncertain outcome must be reconciled by the caller, not blindly retried.
		if ctx.Err()!=nil{return repository.Record{},ctx.Err()}
		if _,readErr:=s.read(ctx,k);readErr==nil{return repository.Record{},repository.ErrVersionConflict}
		return repository.Record{},err
	}
	return next,nil
}

func(s *Store) replace(ctx context.Context,k repository.GroupKey,v uint64,r repository.Record,wasDeleted,deleteNow bool)(repository.Record,error){
	id,err:=identity(k);if err!=nil{return repository.Record{},err}
	if v==0||v>=math.MaxInt64{return repository.Record{},repository.ErrVersionConflict}
	next,err:=repository.Next(r,v);if err!=nil{return repository.Record{},err}
	b,err:=json.Marshal(next);if err!=nil{return repository.Record{},repository.ErrInvalidRecord}
	oldFlag,newFlag:=0,0
	if wasDeleted{oldFlag=1}
	if deleteNow{newFlag=1}
	res,err:=s.db.ExecContext(ctx,s.query("UPDATE settings_groups SET version=?,deleted=?,payload=? WHERE id=? AND scope_key=? AND group_name=? AND version=? AND deleted=?"),int64(next.Version),newFlag,string(b),id,k.Scope,k.Group,int64(v),oldFlag)
	if err!=nil{return repository.Record{},err}
	n,err:=res.RowsAffected();if err!=nil{return repository.Record{},err}
	if n!=1{return repository.Record{},repository.ErrVersionConflict}
	return next,nil
}

func(s *Store) CompareAndSwap(ctx context.Context,k repository.GroupKey,v uint64,r repository.Record)(repository.Record,error){
	return s.replace(ctx,k,v,r,false,false)
}

func(s *Store) Delete(ctx context.Context,k repository.GroupKey,v uint64)error{
	_,err:=s.replace(ctx,k,v,repository.Record{},false,true)
	return err
}
