package run

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/huangchengsir/pipewright/internal/configstate"
	"github.com/huangchengsir/pipewright/internal/store"
	"github.com/huangchengsir/pipewright/internal/tenancy"
)

// GlobalConcurrencyMax 是管理员可设置的全局同时运行上限硬上限。
const GlobalConcurrencyMax = 128

// ErrInvalidGlobalConcurrency 表示全局并发上限非法(允许 0=跟随环境/默认,或 1..128)。
var ErrInvalidGlobalConcurrency = errors.New("run: invalid global concurrency")

// GlobalConcurrencyConfig 是全局流水线并发配置与当前运行快照。
type GlobalConcurrencyConfig struct {
	// MaxConcurrent 是管理员自定义值;0 表示跟随环境变量/默认 worker 数。
	MaxConcurrent int
	// EffectiveMaxConcurrent 是当前实际生效的全局上限。
	EffectiveMaxConcurrent int
	// Source 是生效来源:custom / environment / default。
	Source string
	// Running / Queued 是当前 pipeline_runs 的状态计数。
	Running int
	Queued  int
	// UpdatedAt 是最近一次保存时间(RFC3339);从未保存则为空。
	UpdatedAt string
}

// GlobalConcurrencyService 持久化全局并发上限,并向 worker pool 提供无锁读取。
//
// 读路径 EffectiveLimit 只读 atomic,调度器可高频调用;写路径落库后更新 atomic
// 并触发 onChange(由 main 注入 pool.Wake),实现修改后立即生效。
type GlobalConcurrencyService struct {
	db         *sql.DB
	envDefault int
	custom     atomic.Int64
	onChange   func()
}

// NewGlobalConcurrencyService 读取单行配置并构造服务。envDefault<=0 时回落默认 worker 数。
func NewGlobalConcurrencyService(db *sql.DB, envDefault int) (*GlobalConcurrencyService, error) {
	if db == nil {
		return nil, errors.New("run: global concurrency requires a database")
	}
	if envDefault < 0 {
		envDefault = 0
	}
	s := &GlobalConcurrencyService{db: db, envDefault: envDefault}
	var raw int
	err := db.QueryRow(`SELECT max_concurrent FROM run_concurrency_settings WHERE id = 1`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("run: load global concurrency: %w", err)
	}
	if raw < 0 || raw > GlobalConcurrencyMax {
		raw = 0 // 损坏/旧值不应阻断启动;下一次保存会纠正。
	}
	s.custom.Store(int64(raw))
	return s, nil
}

// SetOnChange 注册保存成功后的回调(通常是 pool.Wake)。
func (s *GlobalConcurrencyService) SetOnChange(fn func()) {
	s.onChange = fn
}

// EffectiveLimit 返回当前实际全局上限;调度器可高频、无锁调用。
func (s *GlobalConcurrencyService) EffectiveLimit() int {
	if v := s.custom.Load(); v > 0 {
		return int(v)
	}
	if s.envDefault > 0 {
		return s.envDefault
	}
	return defaultConcurrency
}

// Source 返回当前生效来源。
func (s *GlobalConcurrencyService) Source() string {
	if s.custom.Load() > 0 {
		return "custom"
	}
	if s.envDefault > 0 {
		return "environment"
	}
	return "default"
}

// ReadConfiguration 是管理员界面读取入口(包含当前 running/queued 快照)。
func (s *GlobalConcurrencyService) ReadConfiguration(ctx context.Context) (*GlobalConcurrencyConfig, error) {
	if err := tenancy.RequireInstanceAdministrator(ctx, s.db); err != nil {
		return nil, err
	}
	cfg, err := s.readConfiguration(ctx)
	if err != nil {
		return nil, err
	}
	if err := tenancy.RequireInstanceAdministrator(ctx, s.db); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (s *GlobalConcurrencyService) readConfiguration(ctx context.Context) (*GlobalConcurrencyConfig, error) {
	cfg := &GlobalConcurrencyConfig{Source: s.Source(), EffectiveMaxConcurrent: s.EffectiveLimit()}
	var raw int
	err := configstate.Queryer(ctx, s.db).QueryRowContext(ctx,
		`SELECT max_concurrent, updated_at FROM run_concurrency_settings WHERE id = 1`,
	).Scan(&raw, &cfg.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		raw, cfg.UpdatedAt = 0, ""
	} else if err != nil {
		return nil, fmt.Errorf("run: read global concurrency: %w", err)
	}
	cfg.MaxConcurrent = raw
	cfg.EffectiveMaxConcurrent = s.EffectiveLimit()
	cfg.Source = s.Source()

	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(CASE WHEN status='running' THEN 1 ELSE 0 END),0),
		        COALESCE(SUM(CASE WHEN status='queued' THEN 1 ELSE 0 END),0)
		 FROM pipeline_runs`,
	).Scan(&cfg.Running, &cfg.Queued); err != nil {
		return nil, fmt.Errorf("run: count global concurrency: %w", err)
	}
	return cfg, nil
}

// Save 持久化管理员自定义上限;0 表示跟随环境/默认。成功后立即更新内存值并唤醒调度器。
func (s *GlobalConcurrencyService) Save(ctx context.Context, maxConcurrent int) (*GlobalConcurrencyConfig, error) {
	if maxConcurrent < 0 || maxConcurrent > GlobalConcurrencyMax {
		return nil, ErrInvalidGlobalConcurrency
	}
	if err := tenancy.RequireInstanceAdministrator(ctx, s.db); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	err := configstate.WithWriteTxContext(ctx, s.db, func(txctx context.Context, q configstate.DBTX) error {
		if err := tenancy.LockAuthorization(txctx, s.db); err != nil {
			return err
		}
		if err := tenancy.RequireInstanceAdministrator(txctx, s.db); err != nil {
			return err
		}
		statement := store.InsertSQL(store.DialectOf(s.db), "run_concurrency_settings",
			[]string{"id", "max_concurrent", "updated_at"},
			[]string{"?", "?", "?"}, []string{"id"},
			[]string{"max_concurrent", "updated_at"})
		if _, err := q.ExecContext(txctx, statement, 1, maxConcurrent, now); err != nil {
			return fmt.Errorf("run: save global concurrency: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.custom.Store(int64(maxConcurrent))
	if s.onChange != nil {
		s.onChange()
	}
	return s.ReadConfiguration(ctx)
}
