// Package application exposes pure policy preview and read-only legacy inventory.
package application

import "github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"

// Preview uses exactly the resolver that a future consumer can call. It does not grant
// authority, load relationships, publish revisions or persist decisions.
func Preview(schedule domain.Schedule, context domain.Context, keys ...domain.Key) ([]domain.Decision, error) {
	return schedule.Resolve(context, keys...)
}
