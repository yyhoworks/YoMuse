package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func computeJobNextRun(ctx context.Context, spec JobSpec, now time.Time) time.Time {
	if spec.NextRun != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		return spec.NextRun(ctx, now)
	}
	if spec.Interval > 0 {
		return now.Add(spec.Interval)
	}
	return time.Time{}
}

// RegisterJob adds a scheduled background job to the registry.
func (s *Service) RegisterJob(spec JobSpec) {
	s.mu.Lock()
	baseCtx := s.svcCtx
	s.mu.Unlock()
	next := computeJobNextRun(baseCtx, spec, time.Now())

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.jobs[spec.ID]; !exists {
		s.jobOrder = append(s.jobOrder, spec.ID)
	}
	s.jobs[spec.ID] = &jobState{spec: spec, nextRun: next}
}

// RescheduleJob recomputes nextRun for a dynamic-schedule job after its configuration changes.
func (s *Service) RescheduleJob(id string) {
	s.mu.Lock()
	st, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	spec := st.spec
	baseCtx := s.svcCtx
	s.mu.Unlock()

	next := computeJobNextRun(baseCtx, spec, time.Now())
	s.mu.Lock()
	if cur, exists := s.jobs[id]; exists && !cur.running {
		cur.nextRun = next
	}
	s.mu.Unlock()
}

// StartScheduler runs registered interval jobs until ctx is cancelled.
func (s *Service) StartScheduler(ctx context.Context) {
	s.svcCtx = ctx
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.runDueJobs(now)
			}
		}
	}()
}

func (s *Service) isJobEnabled(ctx context.Context, id string) bool {
	s.mu.Lock()
	fn := s.jobEnabledCheck
	s.mu.Unlock()
	if fn == nil {
		return true
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return fn(ctx, id)
}

func (s *Service) runDueJobs(now time.Time) {
	s.mu.Lock()
	baseCtx := s.svcCtx
	var candidates []string
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		schedulable := st.spec.Interval > 0 || st.spec.NextRun != nil
		if schedulable && !st.running && !st.nextRun.IsZero() && !now.Before(st.nextRun) {
			candidates = append(candidates, id)
		}
	}
	s.mu.Unlock()
	for _, id := range candidates {
		if !s.isJobEnabled(baseCtx, id) {
			s.mu.Lock()
			st, ok := s.jobs[id]
			var spec JobSpec
			if ok {
				spec = st.spec
			}
			s.mu.Unlock()
			if ok {
				next := computeJobNextRun(baseCtx, spec, now)
				s.mu.Lock()
				if cur, exists := s.jobs[id]; exists {
					cur.nextRun = next
				}
				s.mu.Unlock()
			}
			continue
		}
		_, _ = s.TriggerJob(id)
	}
}

// TriggerJob runs one registered scheduler job under the service-lifetime context with single-flight protection.
func (s *Service) TriggerJob(id string) (bool, error) {
	s.mu.Lock()
	baseCtx := s.svcCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	s.mu.Unlock()
	if !s.isJobEnabled(baseCtx, id) {
		return false, fmt.Errorf("该工具已在「管理工具箱」中停用，请先重新启用")
	}

	s.mu.Lock()
	st, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return false, fmt.Errorf("未找到定时任务 %s", id)
	}
	if st.running {
		s.mu.Unlock()
		return false, nil
	}
	st.running = true
	spec := st.spec
	baseCtx = s.svcCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(baseCtx, 15*time.Minute)
	st.cancel = cancel
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer cancel()
		s.logs.Add("INFO", "scheduler", fmt.Sprintf("开始执行 %s", spec.Name))
		err := spec.Run(runCtx)
		finishedAt := time.Now()
		next := computeJobNextRun(baseCtx, spec, finishedAt)
		s.mu.Lock()
		st.running = false
		st.cancel = nil
		st.lastRun = finishedAt
		st.nextRun = next
		if err != nil {
			st.lastErr = err.Error()
			s.logs.Add("ERROR", "scheduler", fmt.Sprintf("%s 执行失败: %v", spec.Name, err))
		} else {
			st.lastErr = ""
			s.logs.Add("INFO", "scheduler", fmt.Sprintf("%s 执行完成", spec.Name))
		}
		s.mu.Unlock()
	}()
	return true, nil
}

// RunJobSync runs a registered scheduler job synchronously with bounded timeout for interactive feedback.
func (s *Service) RunJobSync(ctx context.Context, id string) (time.Duration, error) {
	if !s.isJobEnabled(ctx, id) {
		return 0, fmt.Errorf("该工具已在「管理工具箱」中停用，请先重新启用")
	}
	s.mu.Lock()
	st, ok := s.jobs[id]
	if !ok {
		s.mu.Unlock()
		return 0, fmt.Errorf("未找到定时任务 %s", id)
	}
	if st.running {
		s.mu.Unlock()
		return 0, fmt.Errorf("%s 正在运行中，请稍候", st.spec.Name)
	}
	st.running = true
	spec := st.spec
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	st.cancel = cancel
	s.mu.Unlock()

	defer cancel()
	start := time.Now()
	s.logs.Add("INFO", "scheduler", fmt.Sprintf("手动触发 %s", spec.Name))
	err := spec.Run(runCtx)
	elapsed := time.Since(start)

	finishedAt := time.Now()
	next := computeJobNextRun(ctx, spec, finishedAt)
	s.mu.Lock()
	st.running = false
	st.cancel = nil
	st.lastRun = finishedAt
	st.nextRun = next
	if err != nil {
		st.lastErr = err.Error()
		s.logs.Add("ERROR", "scheduler", fmt.Sprintf("%s 执行失败 (%s): %v", spec.Name, elapsed.Round(time.Millisecond), err))
	} else {
		st.lastErr = ""
		s.logs.Add("INFO", "scheduler", fmt.Sprintf("%s 执行完成 (%s)", spec.Name, elapsed.Round(time.Millisecond)))
	}
	s.mu.Unlock()
	return elapsed, err
}

// CancelJob cancels an in-flight scheduled or sync job run if active.
func (s *Service) CancelJob(id string) bool {
	s.mu.Lock()
	st, ok := s.jobs[id]
	var cancel context.CancelFunc
	if ok && st.running && st.cancel != nil {
		cancel = st.cancel
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// ListJobs returns MP3-compatible scheduler job rows for dashboard & service views.
func (s *Service) ListJobs() []map[string]any {
	s.mu.Lock()
	ids := append([]string(nil), s.jobOrder...)
	baseCtx := s.svcCtx
	s.mu.Unlock()

	disabledMap := make(map[string]bool, len(ids))
	for _, id := range ids {
		disabledMap[id] = !s.isJobEnabled(baseCtx, id)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(s.jobOrder))
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		disabled := disabledMap[id]
		status := "等待"
		if st.running {
			if disabled {
				status = "正在停止"
			} else {
				status = "正在运行"
			}
		} else if disabled {
			status = "已停用"
		}
		next := ""
		if !disabled && !st.nextRun.IsZero() {
			next = st.nextRun.Format("2006-01-02 15:04:05")
		}
		lastRun := ""
		if !st.lastRun.IsZero() {
			lastRun = st.lastRun.Format("2006-01-02 15:04:05")
		}
		out = append(out, map[string]any{
			"id":       st.spec.ID,
			"name":     st.spec.Name,
			"provider": st.spec.Provider,
			"status":   status,
			"disabled": disabled,
			"next_run": next,
			"last_run": lastRun,
			"last_err": st.lastErr,
		})
	}
	return out
}

func (s *Service) handleScheduler(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, s.ListJobs())
}

func (s *Service) handleRunScheduler(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.URL.Query().Get("jobid"))
	syncMode := r.URL.Query().Get("sync") == "1" || strings.EqualFold(r.URL.Query().Get("sync"), "true")
	var body struct {
		JobID string `json:"jobid"`
		Sync  bool   `json:"sync"`
	}
	if r.Body != nil && r.Method != http.MethodGet {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if jobID == "" {
		jobID = strings.TrimSpace(body.JobID)
	}
	if body.Sync {
		syncMode = true
	}
	if syncMode {
		elapsed, err := s.RunJobSync(r.Context(), jobID)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.OKMessage(w, fmt.Sprintf("执行完成（耗时 %dms）", elapsed.Milliseconds()), map[string]any{
			"started":    true,
			"done":       true,
			"elapsed_ms": elapsed.Milliseconds(),
		})
		return
	}
	started, err := s.TriggerJob(jobID)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, err.Error())
		return
	}
	msg := "任务已触发"
	if !started {
		msg = "任务已在运行中"
	}
	httpx.OKMessage(w, msg, map[string]any{"started": started})
}
