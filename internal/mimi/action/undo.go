package action

import (
	"context"
	"errors"
	"fmt"

	"idios/internal/domain"
	"idios/internal/mimi/workspace"
	"idios/internal/ports"
)

// ErrCannotUndo means a file no longer contains the exact content produced by
// the approved change, so restoring the prior version would overwrite newer work.
var ErrCannotUndo = errors.New("the file changed since it was last seen")

// Undo restores an approved change only if the file still has its expected hash.
// Calling Undo is itself an explicit user action; the request and outcome are audited.
func Undo(ctx context.Context, access Access, store ports.MimiStore, id string) (domain.MimiChange, error) {
	change, err := store.MimiChange(ctx, id)
	if err != nil {
		return domain.MimiChange{}, err
	}
	if change.Status != domain.MimiChangeApplied && change.Status != domain.MimiChangePending {
		return domain.MimiChange{}, fmt.Errorf("%w: only an applied change can be undone", ErrCannotUndo)
	}

	resource := change.Directory + "/" + change.Path
	capability := domain.AgentCapabilityFilesystemWrite
	record := context.WithoutCancel(ctx)
	if err := store.AuditMimiAction(ctx, capability, resource, "action.undo_requested", "pending", "undo "+change.ID); err != nil {
		return domain.MimiChange{}, fmt.Errorf("nothing was undone: the request could not be audited: %w", err)
	}

	err = access(func(root *workspace.Root) error {
		if root.Path() != change.Directory {
			return fmt.Errorf("%w: it belongs to another folder", ErrCannotUndo)
		}
		if change.Existed {
			return root.Replace(change.Path, change.AfterHash, change.Before)
		}
		return root.Remove(change.Path, change.AfterHash)
	})
	if errors.Is(err, workspace.ErrChanged) {
		err = fmt.Errorf("%w: %v", ErrCannotUndo, err)
	}
	if err != nil {
		_ = store.AuditMimiAction(record, capability, resource, "action.undo_failed", "failed", err.Error())
		return domain.MimiChange{}, err
	}

	if err := store.SetMimiChangeStatus(record, change.ID, domain.MimiChangeUndone); err != nil {
		_ = store.AuditMimiAction(record, capability, resource, "action.undo_failed", "failed", err.Error())
		return domain.MimiChange{}, fmt.Errorf("file restored but change status could not be updated: %w", err)
	}
	change.Status = domain.MimiChangeUndone
	change.UpdatedAt = domain.Now()

	if err := store.AuditMimiAction(record, capability, resource, "action.undone", "allowed", "undo "+change.ID); err != nil {
		return change, fmt.Errorf("file restored but undo outcome could not be audited: %w", err)
	}
	return change, nil
}
