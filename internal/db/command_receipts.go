package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"videocutlist/internal/jobs/model"
)

// CommandReceiptResult stores opaque resource IDs for a durable non-job command.
type CommandReceiptResult struct {
	ResourceIDs []string
}

func lookupCommandReceipt(ctx context.Context, queryer jobQueryRower, command model.CommandAdmission) (CommandReceiptResult, bool, error) {
	if err := model.ValidateCommandAdmission(command); err != nil {
		return CommandReceiptResult{}, false, err
	}
	var kind, target, digest, resourceIDsJSON string
	err := queryer.QueryRowContext(ctx, `SELECT command_kind,command_target,payload_digest,resource_refs_json
FROM command_admissions WHERE command_scope=? AND idempotency_key=?`, command.Scope, command.Key).Scan(&kind, &target, &digest, &resourceIDsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return CommandReceiptResult{}, false, nil
	}
	if err != nil {
		return CommandReceiptResult{}, false, err
	}
	if kind != command.Kind || target != command.Target || digest != command.Digest {
		return CommandReceiptResult{}, false, model.ErrAdmissionConflict
	}
	var resourceIDs []string
	if err := json.Unmarshal([]byte(resourceIDsJSON), &resourceIDs); err != nil || len(resourceIDs) == 0 {
		return CommandReceiptResult{}, false, errors.New("invalid stored command receipt resources")
	}
	for _, id := range resourceIDs {
		if id == "" {
			return CommandReceiptResult{}, false, errors.New("invalid stored command receipt resources")
		}
	}
	return CommandReceiptResult{ResourceIDs: resourceIDs}, true, nil
}

func insertCommandReceipt(ctx context.Context, tx *sql.Tx, command model.CommandAdmission, resourceIDs []string) error {
	if tx == nil || len(resourceIDs) == 0 {
		return errors.New("command receipt transaction and resources are required")
	}
	if err := model.ValidateCommandAdmission(command); err != nil {
		return err
	}
	for _, id := range resourceIDs {
		if id == "" {
			return errors.New("command receipt resources are required")
		}
	}
	data, err := json.Marshal(resourceIDs)
	if err != nil {
		return fmt.Errorf("encode command receipt resources: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO command_admissions
(command_scope,idempotency_key,command_kind,command_target,payload_digest,resource_refs_json,created_at)
VALUES (?,?,?,?,?,?,?)`, command.Scope, command.Key, command.Kind, command.Target, command.Digest, string(data), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("record command receipt: %w", err)
	}
	return nil
}
