// Package installation owns the opaque identity persisted with one VideoCutList database.
package installation

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// Storage persists and explicitly replaces an installation identity.
type Storage interface {
	GetOrCreate(context.Context, string) (string, error)
	Reidentify(context.Context, string) (string, error)
}

// Service creates identities and delegates their durable storage.
type Service struct{ storage Storage }

func NewService(storage Storage) (*Service, error) {
	if storage == nil {
		return nil, errors.New("installation storage is required")
	}
	return &Service{storage: storage}, nil
}

// ID loads the persistent identity, creating it only when this database has none.
func (s *Service) ID(ctx context.Context) (string, error) {
	candidate, err := newID()
	if err != nil {
		return "", err
	}
	return s.storage.GetOrCreate(ctx, candidate)
}

// Reidentify explicitly replaces this database's identity, for cloned databases.
func (s *Service) Reidentify(ctx context.Context) (string, error) {
	identity, err := newID()
	if err != nil {
		return "", err
	}
	return s.storage.Reidentify(ctx, identity)
}

func newID() (string, error) {
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("generate installation identity: %w", err)
	}
	return "inst_" + base64.RawURLEncoding.EncodeToString(secret), nil
}
