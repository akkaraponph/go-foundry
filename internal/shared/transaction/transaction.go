// Package transaction adds value-returning helpers on top of the callback
// style unit of work (WithinTx, WithinTenant), so callers do not have to
// declare a result variable outside the callback and assign it inside.
//
// It depends only on the standard library, so services can use it without
// importing the database platform package.
package transaction

import "context"

// Runner runs fn atomically. ports.UnitOfWork, store.UnitOfWork (PostgreSQL) and the
// in-memory store all satisfy it.
type Runner interface {
	WithinTx(ctx context.Context, fn func(context.Context) error) error
}

// TenantRunner runs fn atomically within one tenant's scope. A is the access
// type the runner accepts, such as tenant.Access.
type TenantRunner[A any] interface {
	WithinTenant(ctx context.Context, access A, fn func(context.Context) error) error
}

// Do runs fn in a transaction and returns its value. On error it returns the
// zero value, so a partial result never escapes a rolled-back transaction.
// Pass the context given to fn to every repository call that must join it.
//
// The result converts straight into a mo.Result:
//
//	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (Page, error) {
//		...
//	}))
func Do[T any](ctx context.Context, r Runner, fn func(context.Context) (T, error)) (T, error) {
	var out T
	err := r.WithinTx(ctx, func(txCtx context.Context) error {
		value, err := fn(txCtx)
		if err != nil {
			return err
		}
		out = value
		return nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// DoTenant is Do for a tenant-scoped unit of work.
func DoTenant[A, T any](ctx context.Context, r TenantRunner[A], access A, fn func(context.Context) (T, error)) (T, error) {
	var out T
	err := r.WithinTenant(ctx, access, func(txCtx context.Context) error {
		value, err := fn(txCtx)
		if err != nil {
			return err
		}
		out = value
		return nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}
