package application

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// The guard has a named refusal so unrelated CHECK violations keep their own
// errors. This also covers a direct reference that became unavailable between
// validation and the write, including a committed purge intent.
func documentReferenceUnavailable(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514" &&
		pgErr.ConstraintName == "document_reference_unavailable"
}
