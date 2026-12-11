package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/huangchengsir/pipewright/internal/audit"
	"github.com/huangchengsir/pipewright/internal/run"
)

// runConcurrencyDTO 是全局流水线并发设置的对外响应体。
type runConcurrencyDTO struct {
	MaxConcurrent          int    `json:"maxConcurrent"`
	EffectiveMaxConcurrent int    `json:"effectiveMaxConcurrent"`
	Source                 string `json:"source"`
	Running                int    `json:"running"`
	Queued                 int    `json:"queued"`
	UpdatedAt              string `json:"updatedAt,omitempty"`
}

func toRunConcurrencyDTO(cfg *run.GlobalConcurrencyConfig) runConcurrencyDTO {
	return runConcurrencyDTO{
		MaxConcurrent:          cfg.MaxConcurrent,
		EffectiveMaxConcurrent: cfg.EffectiveMaxConcurrent,
		Source:                 cfg.Source,
		Running:                cfg.Running,
		Queued:                 cfg.Queued,
		UpdatedAt:              cfg.UpdatedAt,
	}
}

func writeRunConcurrencyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, run.ErrInvalidGlobalConcurrency):
		writeError(w, http.StatusUnprocessableEntity, "invalid_concurrency", "并发上限非法(须为 0..128 的整数;0 表示跟随环境默认)")
	default:
		accessError(w, err)
	}
}

// GET /api/settings/run-concurrency — 读取全局并发设置与当前运行快照。
func makeGetRunConcurrencyHandler(svc *run.GlobalConcurrencyService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeError(w, http.StatusServiceUnavailable, "internal", "全局并发服务未初始化")
			return
		}
		cfg, err := svc.ReadConfiguration(r.Context())
		if err != nil {
			writeRunConcurrencyError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toRunConcurrencyDTO(cfg))
	}
}

// PUT /api/settings/run-concurrency — 保存全局并发上限(0 = 跟随环境/默认)。
func makeSetRunConcurrencyHandler(svc *run.GlobalConcurrencyService, aud audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeError(w, http.StatusServiceUnavailable, "internal", "全局并发服务未初始化")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var req struct {
			MaxConcurrent *int `json:"maxConcurrent"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MaxConcurrent == nil {
			writeError(w, http.StatusBadRequest, "bad_request", "请求体格式错误")
			return
		}
		cfg, err := svc.Save(r.Context(), *req.MaxConcurrent)
		if err != nil {
			writeRunConcurrencyError(w, err)
			return
		}
		recordAudit(r.Context(), aud, audit.Entry{
			Actor:      auditActor,
			Action:     "run_concurrency_update",
			TargetType: "run_concurrency_settings",
			TargetID:   "1",
			Detail: map[string]any{
				"maxConcurrent":          cfg.MaxConcurrent,
				"effectiveMaxConcurrent": cfg.EffectiveMaxConcurrent,
			},
			IP: clientIP(r),
		})
		writeJSON(w, http.StatusOK, toRunConcurrencyDTO(cfg))
	}
}
