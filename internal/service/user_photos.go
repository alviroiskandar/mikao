package service

import (
	"context"
	"fmt"
	"uuid"
)

// MaxUserPhotos is how many photos UserPhotos finds in one call to the server.
const MaxUserPhotos = 40

// UserPhotos returns the URLs of the photos of users by their ids, for those
// who have one and whom the account's server knows. With
// Abilities.PhotosByName, they can be found without mikao, and this is refused.
func (s *Service) UserPhotos(ctx context.Context, actor Actor, id uuid.UUID, userIDs []string) (map[string]string, error) {
	switch {
	case len(userIDs) == 0 || len(userIDs) > MaxUserPhotos:
		return nil, &InputError{"ids", fmt.Sprintf("must be 1 to %d", MaxUserPhotos)}
	case !areIDs(userIDs):
		return nil, &InputError{"ids", "are not ids of different users"}
	}
	var photos map[string]string
	err := s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) (err error) {
		if photos, err = a.Photos(ctx, userIDs); err != nil {
			return err
		}
		return a.checkAnswer(photos)
	})
	return photos, err
}
