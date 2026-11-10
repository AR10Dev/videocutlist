package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"videocutlist/internal/jobs/model"
)

func validOptionalCommandKey(key string) bool {
	return key == "" || model.ValidCommandKey(key)
}

func mcpCommandAdmission(key, credentialID, operation, target string, payload any) (model.CommandAdmission, error) {
	if !model.ValidCommandKey(key) || !validCredentialID(credentialID) || operation == "" || target == "" {
		return model.CommandAdmission{}, ErrInvalidInput
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return model.CommandAdmission{}, ErrInvalidInput
	}
	digest := sha256.Sum256(data)
	command := model.CommandAdmission{
		Key: key, Scope: "mcp:" + credentialID + ":" + operation,
		Kind: operation, Target: target, Digest: hex.EncodeToString(digest[:]),
	}
	if err := model.ValidateCommandAdmission(command); err != nil {
		return model.CommandAdmission{}, ErrInvalidInput
	}
	return command, nil
}
