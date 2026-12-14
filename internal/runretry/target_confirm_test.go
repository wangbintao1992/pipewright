package runretry

import (
	"context"
	"errors"
	"testing"

	"github.com/huangchengsir/pipewright/internal/configstate"
	"github.com/huangchengsir/pipewright/internal/store"
	"github.com/huangchengsir/pipewright/internal/storetest"
)

func TestConfirmTargetRequiresRealReaderExitAndSettlesHolds(t *testing.T) {
	storetest.ForEachDialect(t, func(t *testing.T, st *store.Store) {
		ctx := context.Background()
		f := newFixture(t, st)
		request, err := f.s.Submit(ctx, f.root, submitFor(f.plan(t), "target-confirm"))
		if err != nil {
			t.Fatal(err)
		}
		id := request.AttemptRunID
		prepared, err := f.s.Prepare(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ex, _ := ExecutionFrom(prepared)
		node := f.nodes["b"]
		if err = ex.Begin(prepared, node); err != nil {
			t.Fatal(err)
		}
		op, err := f.s.BeginTarget(prepared, id, node, "server", TargetProof{Kind: "command", ConfigHash: "private", ConnectionFingerprint: "binding"})
		if err != nil {
			t.Fatal(err)
		}
		proof := op.Proof
		proof.ExitKnown = false
		if err = f.s.FinishTarget(ctx, id, node.Key, op.ID, "outcome_unknown", proof); err != nil {
			t.Fatal(err)
		}
		if _, err = f.db.Exec("UPDATE pipeline_runs SET status='failed' WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
		if err = f.s.Complete(ctx, id, "failed"); err != nil {
			t.Fatal(err)
		}

		// A browser or a stale operation cannot manufacture an exit proof.
		if err = f.s.ConfirmTarget(ctx, id, TargetConfirmation{OperationID: op.ID, Outcome: "failed", Note: "operator checked the host", Actor: "admin"}); !errors.Is(err, ErrBlocked) {
			t.Fatalf("confirmation without reader exit: %v", err)
		}

		if err = configstate.StartActivityReaders(id, "test-owner"); err != nil {
			t.Fatal(err)
		}
		configstate.RecordActivityReadersExited(id, "test-owner")
		if err = f.s.MarkReaderExit(ctx, id, id, "test-owner"); err != nil {
			t.Fatal(err)
		}

		report, err := f.s.Reconcile(ctx, id)
		if err != nil || report.Drained {
			t.Fatalf("unresolved target was treated as drained: %+v %v", report, err)
		}
		if len(report.Targets) != 1 || report.Targets[0].OperationID != op.ID || report.Targets[0].NodeKey != node.Key {
			t.Fatalf("unresolved target not exposed for confirmation: %+v", report.Targets)
		}

		if err = f.s.ConfirmTarget(ctx, id, TargetConfirmation{OperationID: op.ID, Outcome: "failed", Note: "operator checked the host", Actor: "admin"}); err != nil {
			t.Fatal(err)
		}
		saved, err := f.s.TargetOperation(ctx, id, node.Key, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		if saved.State != "failed" || !saved.Proof.ExitKnown || saved.Proof.ExitCode == 0 || saved.Proof.ExitConfirmedBy != "admin" || saved.Proof.ExitConfirmNote == "" {
			t.Fatalf("confirmation not recorded: %+v", saved)
		}
		// Same decision is idempotent; a different one is a conflict.
		if err = f.s.ConfirmTarget(ctx, id, TargetConfirmation{OperationID: op.ID, Outcome: "failed", Note: "again", Actor: "admin"}); err != nil {
			t.Fatal(err)
		}
		if err = f.s.ConfirmTarget(ctx, id, TargetConfirmation{OperationID: op.ID, Outcome: "success", Note: "flip", Actor: "admin"}); !errors.Is(err, ErrConflict) {
			t.Fatalf("conflicting confirmation: %v", err)
		}
		report, err = f.s.Reconcile(ctx, id)
		if err != nil || !report.Drained {
			t.Fatalf("reconcile after confirmation: %+v %v", report, err)
		}
		var active int
		if err = f.db.QueryRow("SELECT COUNT(*) FROM project_activity WHERE run_id=? AND released_at IS NULL", id).Scan(&active); err != nil {
			t.Fatal(err)
		}
		if active != 0 {
			t.Fatalf("confirmed target retained %d holds", active)
		}
		configstate.ForgetActivityReaders(id, "test-owner")
	})
}

func TestConfirmTargetRejectsMissingNoteAndUnknownOperation(t *testing.T) {
	storetest.ForEachDialect(t, func(t *testing.T, st *store.Store) {
		ctx := context.Background()
		f := newFixture(t, st)
		if err := f.s.ConfirmTarget(ctx, f.root, TargetConfirmation{OperationID: "missing", Outcome: "failed", Note: "  ", Actor: "admin"}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("empty note: %v", err)
		}
		if err := f.s.ConfirmTarget(ctx, f.root, TargetConfirmation{OperationID: "missing", Outcome: "failed", Note: "checked", Actor: "admin"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown operation: %v", err)
		}
	})
}
