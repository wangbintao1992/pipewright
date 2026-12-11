package run

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGlobalConcurrencyServiceDefaultEnvAndSave(t *testing.T) {
	ctx := context.Background()

	db := testDB(t)
	svc, err := NewGlobalConcurrencyService(db, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.EffectiveLimit(); got != defaultConcurrency {
		t.Fatalf("default effective=%d want %d", got, defaultConcurrency)
	}
	cfg, err := svc.ReadConfiguration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConcurrent != 0 || cfg.EffectiveMaxConcurrent != defaultConcurrency || cfg.Source != "default" {
		t.Fatalf("default config=%+v", cfg)
	}

	saved, err := svc.Save(ctx, 8)
	if err != nil {
		t.Fatal(err)
	}
	if saved.MaxConcurrent != 8 || saved.EffectiveMaxConcurrent != 8 || saved.Source != "custom" {
		t.Fatalf("saved config=%+v", saved)
	}
	reloaded, err := NewGlobalConcurrencyService(db, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.EffectiveLimit(); got != 8 {
		t.Fatalf("reloaded effective=%d want 8", got)
	}

	// 0 clears the custom override and falls back to the environment default.
	if _, err := svc.Save(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if got := svc.EffectiveLimit(); got != defaultConcurrency {
		t.Fatalf("cleared effective=%d want %d", got, defaultConcurrency)
	}

	envDB := testDB(t)
	envSvc, err := NewGlobalConcurrencyService(envDB, 12)
	if err != nil {
		t.Fatal(err)
	}
	envCfg, err := envSvc.ReadConfiguration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if envCfg.Source != "environment" || envCfg.EffectiveMaxConcurrent != 12 {
		t.Fatalf("env config=%+v", envCfg)
	}

	for _, bad := range []int{-1, GlobalConcurrencyMax + 1} {
		if _, err := svc.Save(ctx, bad); !errors.Is(err, ErrInvalidGlobalConcurrency) {
			t.Fatalf("Save(%d) err=%v want ErrInvalidGlobalConcurrency", bad, err)
		}
	}
}

func TestGlobalConcurrencyServiceSnapshotsRunningAndQueued(t *testing.T) {
	db := testDB(t)
	svc, err := NewGlobalConcurrencyService(db, 0)
	if err != nil {
		t.Fatal(err)
	}
	project := seedProject(t, db)
	now := time.Now().UTC().Format(time.RFC3339)
	for id, status := range map[string]string{
		"run-running": "running",
		"run-queued":  "queued",
		"run-done":    "success",
	} {
		if _, err := db.Exec(`INSERT INTO pipeline_runs(id,project_id,status,created_at) VALUES(?,?,?,?)`, id, project, status, now); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := svc.ReadConfiguration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Running != 1 || cfg.Queued != 1 {
		t.Fatalf("snapshot running=%d queued=%d", cfg.Running, cfg.Queued)
	}
}
