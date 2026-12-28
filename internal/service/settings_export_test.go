package service

import (
	"context"

	"mikao/internal/netguard"
)

// CheckNewConnection runs the check in a transaction of its own.
func (s *Service) CheckNewConnection(ctx context.Context, actor Actor, origin netguard.Origin) error {
	return s.read(ctx, actor, func(op *operation) error { return op.checkNewConnection(ctx, actor.userID, origin) })
}
