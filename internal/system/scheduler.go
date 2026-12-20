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

// RegisterJob adds a scheduled background job to the registry.
func (s *Service) RegisterJob(spec JobSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.jobs[spec.ID]; !exists {
		s.jobOrder = append(s.jobOrder, spec.ID)
	}
	next := time.Now().Add(spec.Interval)
	if spec.Interval <= 0 {
		next = time.Time{}
	}
	s.jobs[spec.ID] = &jobState{spec: spec, nextRun: next}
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

func (s *Service) runDueJobs(now time.Time) {
	s.mu.Lock()
	var due []string
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		if st.spec.Interval > 0 && !st.running && !st.nextRun.IsZero() && !now.Before(st.nextRun) {
			due = append(due, id)
		}
	}
	s.mu.Unlock()
	for _, id := range due {
		_, _ = s.TriggerJob(id)
	}
}

// TriggerJob runs one registered scheduler job under the service-lifetime context with single-flight protection.
func (s *Service) TriggerJob(id string) (bool, error) {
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
	baseCtx := s.svcCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		s.logs.Add("INFO", "scheduler", fmt.Sprintf("开始执行 %s", spec.Name))
		runCtx, cancel := context.WithTimeout(baseCtx, 15*time.Minute)
		defer cancel()
		err := spec.Run(runCtx)
		s.mu.Lock()
		st.running = false
		st.lastRun = time.Now()
		if spec.Interval > 0 {
			st.nextRun = st.lastRun.Add(spec.Interval)
		}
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
	s.mu.Unlock()

	start := time.Now()
	s.logs.Add("INFO", "scheduler", fmt.Sprintf("手动触发 %s", spec.Name))
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err := spec.Run(runCtx)
	elapsed := time.Since(start)

	s.mu.Lock()
	st.running = false
	st.lastRun = time.Now()
	if spec.Interval > 0 {
		st.nextRun = st.lastRun.Add(spec.Interval)
	}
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

// ListJobs returns MP3-compatible scheduler job rows for dashboard & service views.
func (s *Service) ListJobs() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(s.jobOrder))
	for _, id := range s.jobOrder {
		st := s.jobs[id]
		status := "等待"
		if st.running {
			status = "正在运行"
		}
		next := ""
		if !st.nextRun.IsZero() {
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
	if r.Body != nil {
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
