package mcp

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	store "videocutlist/internal/db"
)

func (s *CredentialStore) Authenticate(ctx context.Context, token string) (Credential, error) {
	tokenIdentifier, ok := parseTokenIdentifier(token)
	if !ok {
		return Credential{}, ErrCredentialUnauthorized
	}
	record, err := s.getByTokenIdentifier(ctx, tokenIdentifier)
	if errors.Is(err, ErrCredentialNotFound) {
		return Credential{}, ErrCredentialUnauthorized
	}
	if err != nil {
		return Credential{}, err
	}
	if subtle.ConstantTimeCompare([]byte(record.tokenVerifier), []byte(tokenVerifier(token))) != 1 {
		return Credential{}, ErrCredentialUnauthorized
	}
	credential, err := s.TouchLastUsed(ctx, record.ID)
	if err != nil {
		if errors.Is(err, ErrCredentialExpired) || errors.Is(err, ErrCredentialRevoked) {
			return Credential{}, fmt.Errorf("%w: %w", ErrCredentialUnauthorized, err)
		}
		if errors.Is(err, ErrCredentialNotFound) {
			return Credential{}, ErrCredentialUnauthorized
		}
		return Credential{}, err
	}
	return credential, nil
}

func (s *CredentialStore) Authorize(ctx context.Context, token string, permission Permission, resource Resource) (Credential, error) {
	credential, err := s.Authenticate(ctx, token)
	if err != nil {
		return Credential{}, err
	}
	return credential.authorize(permission, resource)
}

func (s *CredentialStore) AuthorizeCredential(ctx context.Context, credentialID string, permission Permission, resource Resource) (Credential, error) {
	credential, err := s.TouchLastUsed(ctx, credentialID)
	if err != nil {
		return Credential{}, fmt.Errorf("%w: %w", ErrCredentialUnauthorized, err)
	}
	return credential.authorize(permission, resource)
}

func (credential Credential) authorize(permission Permission, resource Resource) (Credential, error) {
	if !credential.Allows(permission, resource) {
		if credential.HasPermission(permission) {
			return Credential{}, ErrResourceDenied
		}
		return Credential{}, ErrPermissionDenied
	}
	return credential, nil
}

func (s *CredentialStore) TouchLastUsed(ctx context.Context, id string) (Credential, error) {
	if !validCredentialID(id) {
		return Credential{}, ErrCredentialNotFound
	}
	record, err := s.getRecord(ctx, id)
	if err != nil {
		return Credential{}, err
	}
	now := s.currentTime()
	if err := record.activeAt(now); err != nil {
		return Credential{}, err
	}
	storageRecord, updated, err := s.repository.TouchCredential(ctx, id, formatTime(now))
	if errors.Is(err, store.ErrMCPCredentialNotFound) {
		return Credential{}, ErrCredentialNotFound
	}
	if err != nil {
		return Credential{}, err
	}
	if !updated {
		record, err = credentialFromStorageRecord(storageRecord)
		if err != nil {
			return Credential{}, err
		}
		if statusErr := record.activeAt(s.currentTime()); statusErr != nil {
			return Credential{}, statusErr
		}
	} else {
		record, err = credentialFromStorageRecord(storageRecord)
		if err != nil {
			return Credential{}, err
		}
	}
	record.LastUsedAt = new(now)
	return cloneCredential(record.Credential), nil
}
