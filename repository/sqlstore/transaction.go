package sqlstore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

var _ repository.Transactional = (*Store)(nil)

type executor interface {
	ExecContext(context.Context,string,...any)(sql.Result,error)
	QueryRowContext(context.Context,string,...any)*sql.Row
}

// Transact uses serializable isolation and never silently retries the callback.
// Some engines may return a serialization or busy error: retry the entire
// migration after resolving the conflict. DDL is not part of settings migrations.
func(s *Store) Transact(ctx context.Context,fn func(repository.Repository)error)error{
	if s.root==nil{return errors.New("settings: nested transaction unsupported")}
	if fn==nil{return errors.New("settings: nil transaction callback")}
	tx,err:=s.root.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelSerializable})
	if err!=nil{return err}
	defer tx.Rollback()
	view:=&Store{db:tx,dialect:s.dialect}
	// Expose only the Repository methods to the callback.
	if err=fn(transactionView{view});err!=nil{return err}
	if err=ctx.Err();err!=nil{return err}
	return tx.Commit()
}

type transactionView struct { repository.Repository }
