package repository

import "context"

// Transactional implements atomic, isolated multi-group operations. A successful
// callback commits all changes; an error or panic rolls them back. The callback
// must use only the supplied transaction and must not retain it, start nested
// transactions or perform external side effects. Implementations must serialize
// conflicting access or report an error; callbacks are not automatically retried.
type Transactional interface {
	Repository
	Transact(context.Context, func(Repository) error) error
}
