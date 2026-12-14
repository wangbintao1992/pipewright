package runretry

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huangchengsir/pipewright/internal/configstate"
	"github.com/huangchengsir/pipewright/internal/tenancy"
)

// TargetConfirmation is an explicit administrator assertion that an external
// target whose process exit was never observed has actually ended. It records
// who asserted it and why; it never dispatches or replays the operation.
type TargetConfirmation struct {
	OperationID string
	Outcome     string // "success" or "failed"
	Note        string
	Actor       string
}

const maxTargetConfirmationNote = 500

// ConfirmTarget replaces a permanently missing exit proof with an audited
// operator decision. Every safety condition is re-read inside the write
// transaction:
//   - the target still belongs to this run and is unresolved;
//   - the run is terminal, so no scheduler owns it any more;
//   - the exact runtime owner recorded a real reader exit, so no worker or
//     asynchronous reader can still be touching the target.
//
// Reconcile re-checks drained resources and releases the durable holds; this
// method only settles the target receipt.
func (s *Service) ConfirmTarget(ctx context.Context, runID string, in TargetConfirmation) error {
	runID = strings.TrimSpace(runID)
	in.OperationID = strings.TrimSpace(in.OperationID)
	in.Note = strings.TrimSpace(in.Note)
	in.Actor = strings.TrimSpace(in.Actor)
	if !validIdentity(runID) || !validIdentity(in.OperationID) || in.Actor == "" {
		return ErrInvalid
	}
	if in.Outcome != "success" && in.Outcome != "failed" {
		return ErrInvalid
	}
	if n := utf8.RuneCountInString(in.Note); n == 0 || n > maxTargetConfirmationNote {
		return ErrInvalid
	}
	if err := tenancy.Check(ctx, s.db, "run.retry", "run", runID); err != nil {
		return err
	}
	l, err := s.load(ctx, runID)
	if err != nil {
		return err
	}
	var node string
	err = s.q(ctx).QueryRowContext(ctx, "SELECT node_key FROM run_retry_external_targets WHERE id=? AND attempt_id=?", in.OperationID, runID).Scan(&node)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	op, err := s.TargetOperation(ctx, runID, node, in.OperationID)
	if err != nil {
		return err
	}
	if op.State != "running" && op.State != "outcome_unknown" {
		// A repeated confirmation with the same decision is idempotent; any
		// other post-resolution change must be refused.
		if op.State == in.Outcome && op.Proof.ExitConfirmedBy != "" {
			return nil
		}
		return ErrConflict
	}
	if err := s.requireConfirmable(ctx, s.q(ctx), runID, op); err != nil {
		return err
	}

	proof := op.Proof
	proof.ExitKnown = true
	proof.ExitConfirmedBy = in.Actor
	proof.ExitConfirmedAt = time.Now().UTC().Format(time.RFC3339)
	proof.ExitConfirmNote = in.Note
	if in.Outcome == "success" {
		proof.ExitCode = 0
	} else {
		proof.ExitCode = 1
	}
	cipher, err := s.seal("target", op.RootID, op.ID, proof)
	if err != nil {
		return err
	}
	return configstate.WithWriteTxContext(ctx, s.db, func(txctx context.Context, q configstate.DBTX) error {
		if err := s.lock(txctx, q, l); err != nil {
			return err
		}
		var current string
		if err := q.QueryRowContext(txctx, "SELECT state FROM run_retry_external_targets WHERE id=?", op.ID).Scan(&current); err != nil {
			return err
		}
		if current != "running" && current != "outcome_unknown" {
			if current == in.Outcome {
				return nil
			}
			return ErrConflict
		}
		if err := s.requireConfirmable(txctx, q, runID, op); err != nil {
			return err
		}
		_, err := q.ExecContext(txctx,
			"UPDATE run_retry_external_targets SET state=?,ciphertext=?,updated_at=? WHERE id=? AND state IN ('running','outcome_unknown')",
			in.Outcome, cipher, time.Now().UnixMilli(), op.ID)
		return err
	})
}

func (s *Service) requireConfirmable(ctx context.Context, q configstate.DBTX, runID string, op *TargetOperation) error {
	var status string
	if err := q.QueryRowContext(ctx, "SELECT status FROM pipeline_runs WHERE id=?", runID).Scan(&status); err != nil {
		return err
	}
	if !terminal(status) {
		return ErrBlocked
	}
	if op.Proof.ProcessOwner == "" {
		return ErrBlocked
	}
	var exits int
	if err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM run_retry_reader_exits WHERE attempt_id=? AND runtime_owner=?", runID, op.Proof.ProcessOwner).Scan(&exits); err != nil {
		return err
	}
	if exits == 0 {
		return ErrBlocked
	}
	return nil
}
