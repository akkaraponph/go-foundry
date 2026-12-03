package ports

import "context"

// Transactor is a secondary (outbound) port that runs fn as one atomic unit.
//
// Pass the context given to fn to every repository or service call that must
// join the transaction; calls made with the parent context run outside it.
// Returning an error from fn rolls back every write made through that
// context. Implementations may reject nested transactions, so do not call
// WithinTx again inside fn. Keep fn short and do not perform external I/O
// or start goroutines in it.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
