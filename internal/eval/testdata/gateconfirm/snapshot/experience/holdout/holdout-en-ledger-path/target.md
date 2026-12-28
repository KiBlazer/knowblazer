services/ledger/settlement/worker.go calls retryBatch with maxAttempts=7 and stops when ErrStaleLease is returned.
