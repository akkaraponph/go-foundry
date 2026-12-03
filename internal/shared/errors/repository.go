package errors

// Repository errors give services a common vocabulary across persistence adapters.
var (
	ErrRepositoryNotFound   = NotFound("repository.not_found", "record not found")
	ErrRepositoryDuplicate  = Conflict("repository.duplicate", "record already exists")
	ErrRepositoryReference  = Conflict("repository.reference_conflict", "record conflicts with related data")
	ErrRepositoryConstraint = Invalid("repository.constraint", "record violates a data constraint")
	// ErrRepositoryRetryTransaction means PostgreSQL aborted the transaction.
	// A retry, if appropriate, must rerun the entire transaction.
	ErrRepositoryRetryTransaction = Unavailable("repository.retry_transaction", "transaction could not be completed")
	ErrRepositoryUnavailable      = Unavailable("repository.unavailable", "data store is unavailable")
	ErrRepositoryInternal         = Internal("repository.internal", "data store operation failed")
)
