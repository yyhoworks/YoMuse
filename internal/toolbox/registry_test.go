package toolbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/system"
)

func newTestToolbox(t *testing.T) (*store.Store, *system.Service, *Service) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sysSvc := system.New(t.Context(), st, nil, "test", nil)
	tbSvc := New(st, sysSvc)
	sysSvc.SetJobEnabledCheck(tbSvc.IsJobEnabled)
	return st, sysSvc, tbSvc
}

func TestToolboxPreferencesAndSchedulerGating(t *testing.T) {
	_, sysSvc, tbSvc := newTestToolbox(t)

	ran := 0
	sysSvc.RegisterJob(system.JobSpec{
		ID:       "site_signin",
		Name:     "自动签到",
		Provider: "YOMUSE",
		Run: func(ctx context.Context) error {
			ran++
			return nil
		},
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID:       "rss_poll",
		Name:     "RSS 轮询",
		Provider: "YOMUSE",
		Run: func(ctx context.Context) error {
			ran++
			return nil
		},
	})

	if !tbSvc.IsJobEnabled(t.Context(), "site_signin") {
		t.Fatal("expected site_signin enabled by default")
	}
	if !tbSvc.IsJobEnabled(t.Context(), "rss_poll") {
		t.Fatal("expected non-toolbox core job always enabled")
	}

	disabled := false
	snap, err := tbSvc.UpdatePreference(t.Context(), "site_signin", &disabled, nil)
	if err != nil {
		t.Fatalf("update preference: %v", err)
	}
	if snap.Preset != "custom" {
		t.Fatalf("expected preset=custom after manual toggle, got %q", snap.Preset)
	}
	if tbSvc.IsJobEnabled(t.Context(), "site_signin") {
		t.Fatal("expected site_signin job disabled after preference update")
	}

	// Scheduler should refuse running disabled tool job and report disabled status.
	if _, err := sysSvc.RunJobSync(t.Context(), "site_signin"); err == nil {
		t.Fatal("expected RunJobSync to fail for disabled tool job")
	}
	if ran != 0 {
		t.Fatalf("expected disabled job not to execute, ran=%d", ran)
	}
	jobs := sysSvc.ListJobs()
	foundDisabled := false
	for _, j := range jobs {
		if j["id"] == "site_signin" {
			if j["status"] != "已停用" || j["disabled"] != true {
				t.Fatalf("expected site_signin job status 已停用 & disabled=true, got %+v", j)
			}
			foundDisabled = true
		}
	}
	if !foundDisabled {
		t.Fatal("site_signin missing from ListJobs")
	}
}

func TestToolboxPresetsAndSafetyInvariant(t *testing.T) {
	st, sysSvc, tbSvc := newTestToolbox(t)

	// Ensure ToolQBAutoClean starts disabled and preset "full" never flips it on.
	if err := st.SetSetting(t.Context(), "ToolQBAutoClean", `{"enabled":false,"dry_run":true}`); err != nil {
		t.Fatal(err)
	}

	snap, err := tbSvc.ApplyPreset(t.Context(), "local")
	if err != nil {
		t.Fatalf("apply local preset: %v", err)
	}
	if snap.StrmEnabled || sysSvc.StrmEnabled(t.Context()) {
		t.Fatal("expected local preset to disable STRM module")
	}

	snap, err = tbSvc.ApplyPreset(t.Context(), "lite")
	if err != nil {
		t.Fatalf("apply lite preset: %v", err)
	}
	for _, tool := range snap.Tools {
		want := tool.ID == "qb_clean" || tool.ID == "subscribe_guard"
		if tool.Enabled != want || tool.Visible != want {
			t.Fatalf("lite preset tool %s: got enabled=%v visible=%v, want %v", tool.ID, tool.Enabled, tool.Visible, want)
		}
	}

	snap, err = tbSvc.ApplyPreset(t.Context(), "full")
	if err != nil {
		t.Fatalf("apply full preset: %v", err)
	}
	if !snap.StrmEnabled || !sysSvc.StrmEnabled(t.Context()) {
		t.Fatal("expected full preset to re-enable STRM module")
	}
	raw, _, _ := st.GetSetting(t.Context(), "ToolQBAutoClean")
	if !strings.Contains(raw, `"enabled":false`) {
		t.Fatalf("full preset must never flip ToolQBAutoClean.enabled to true, got %s", raw)
	}
}

func TestToolboxHTTPEndpoints(t *testing.T) {
	_, _, tbSvc := newTestToolbox(t)
	mux := http.NewServeMux()
	tbSvc.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/toolbox/registry", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET registry expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var env struct {
		Success bool             `json:"success"`
		Data    RegistrySnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode registry: %v", err)
	}
	if !env.Success || len(env.Data.Tools) != 6 {
		t.Fatalf("expected 6 builtin tools, got %+v", env)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/preferences", strings.NewReader(`{"id":"tracker_replace","visible":false}`))
	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST preferences expected 200, got %d: %s", postRec.Code, postRec.Body.String())
	}

	presetReq := httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/preset", strings.NewReader(`{"preset":"invalid"}`))
	presetRec := httptest.NewRecorder()
	mux.ServeHTTP(presetRec, presetReq)
	if presetRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid preset expected 400, got %d", presetRec.Code)
	}
}

func TestToolboxDisableCancelsInFlightJobAndConcurrentUpdates(t *testing.T) {
	_, sysSvc, tbSvc := newTestToolbox(t)

	started := make(chan struct{})
	canceled := make(chan struct{})
	sysSvc.RegisterJob(system.JobSpec{
		ID:       "site_signin",
		Name:     "自动签到",
		Provider: "YOMUSE",
		Run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			close(canceled)
			return ctx.Err()
		},
	})

	if ok, err := sysSvc.TriggerJob("site_signin"); err != nil || !ok {
		t.Fatalf("TriggerJob failed: ok=%v err=%v", ok, err)
	}
	<-started

	disabled := false
	if _, err := tbSvc.UpdatePreference(t.Context(), "site_signin", &disabled, nil); err != nil {
		t.Fatalf("disable running tool: %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected disabling tool to cancel in-flight scheduler job")
	}
	sysSvc.WaitJobs()

	// Concurrent preference updates for two different tools must not lose either update.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		v := false
		if _, err := tbSvc.UpdatePreference(t.Context(), "tracker_replace", nil, &v); err != nil {
			t.Errorf("update tracker_replace: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		v := false
		if _, err := tbSvc.UpdatePreference(t.Context(), "remote_identifiers", &v, nil); err != nil {
			t.Errorf("update remote_identifiers: %v", err)
		}
	}()
	wg.Wait()

	doc := tbSvc.LoadPreferences(t.Context())
	if doc.Items["tracker_replace"].Visible {
		t.Fatal("lost concurrent update for tracker_replace.Visible")
	}
	if doc.Items["remote_identifiers"].Enabled {
		t.Fatal("lost concurrent update for remote_identifiers.Enabled")
	}
}
