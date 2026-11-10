package installation

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

type Storage interface {
	GetOrCreate(context.Context, string) (string, error)
	Reidentify(context.Context, string) (string, error)
}

type Service struct{ storage Storage }

func NewService(storage Storage) (*Service, error) {
	if storage == nil {
		return nil, errors.New("installation storage is required")
	}
	return &Service{storage: storage}, nil
}

func (s *Service) ID(ctx context.Context) (string, error) {
	candidate, err := newID()
	if err != nil {
		return "", err
	}
	return s.storage.GetOrCreate(ctx, candidate)
}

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
