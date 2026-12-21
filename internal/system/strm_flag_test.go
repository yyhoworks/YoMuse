package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestStrmEnabledPrecedenceAndEndpoints(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(t.Context(), st, nil, "test", nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Env fallback when DB has no ENABLE_STRM setting yet.
	t.Setenv("YOMUSE_ENABLE_STRM", "false")
	if svc.StrmEnabled(t.Context()) {
		t.Fatal("expected YOMUSE_ENABLE_STRM=false to disable STRM when DB setting unset")
	}

	recGlobal := httptest.NewRecorder()
	mux.ServeHTTP(recGlobal, httptest.NewRequest(http.MethodGet, "/api/v1/system/global", nil))
	var globalEnv struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recGlobal.Body.Bytes(), &globalEnv); err != nil {
		t.Fatalf("decode global: %v", err)
	}
	if globalEnv.Data["ENABLE_STRM"] != false {
		t.Fatalf("expected global ENABLE_STRM=false, got %+v", globalEnv.Data["ENABLE_STRM"])
	}

	var toggled []bool
	svc.SetOnStrmToggled(func(enabled bool) { toggled = append(toggled, enabled) })

	// 2. Saving ENABLE_STRM via POST /api/v1/system/env overrides env var, persists, and triggers callback.
	recSet := httptest.NewRecorder()
	mux.ServeHTTP(recSet, httptest.NewRequest(http.MethodPost, "/api/v1/system/env", strings.NewReader(`{"ENABLE_STRM":true}`)))
	if recSet.Code != http.StatusOK {
		t.Fatalf("POST system/env expected 200, got %d: %s", recSet.Code, recSet.Body.String())
	}
	if !svc.StrmEnabled(t.Context()) {
		t.Fatal("expected persisted ENABLE_STRM=true to override YOMUSE_ENABLE_STRM=false")
	}
	if len(toggled) != 1 || !toggled[0] {
		t.Fatalf("expected onStrmToggled([true]), got %v", toggled)
	}
	if err := svc.SetStrmEnabled(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if len(toggled) != 2 || toggled[1] {
		t.Fatalf("expected onStrmToggled([true, false]), got %v", toggled)
	}
	_ = svc.SetStrmEnabled(t.Context(), true)

	recGetEnv := httptest.NewRecorder()
	mux.ServeHTTP(recGetEnv, httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil))
	var envResp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recGetEnv.Body.Bytes(), &envResp); err != nil {
		t.Fatalf("decode env: %v", err)
	}
	if envResp.Data["ENABLE_STRM"] != true {
		t.Fatalf("expected env ENABLE_STRM=true, got %+v", envResp.Data["ENABLE_STRM"])
	}

	// 3. Generic setting endpoints MUST NOT expose or overwrite ToolScriptConfig:* secrets.
	_ = st.SetSetting(t.Context(), "ToolScriptConfig:demo", `{"api_token":"secret-xyz"}`)
	recGetScriptCfg := httptest.NewRecorder()
	mux.ServeHTTP(recGetScriptCfg, httptest.NewRequest(http.MethodGet, "/api/v1/system/setting/ToolScriptConfig:demo", nil))
	if recGetScriptCfg.Code != http.StatusForbidden {
		t.Fatalf("GET ToolScriptConfig via generic setting expected 403, got %d", recGetScriptCfg.Code)
	}
	recSetScriptCfg := httptest.NewRecorder()
	mux.ServeHTTP(recSetScriptCfg, httptest.NewRequest(http.MethodPost, "/api/v1/system/setting/ToolScriptConfig:demo", strings.NewReader(`{}`)))
	if recSetScriptCfg.Code != http.StatusForbidden {
		t.Fatalf("POST ToolScriptConfig via generic setting expected 403, got %d", recSetScriptCfg.Code)
	}
	recQueryScriptCfg := httptest.NewRecorder()
	mux.ServeHTTP(recQueryScriptCfg, httptest.NewRequest(http.MethodGet, "/api/v1/system/settings?setting_key=ToolScriptConfig:demo", nil))
	if strings.Contains(recQueryScriptCfg.Body.String(), "secret-xyz") {
		t.Fatalf("compat query endpoint leaked script secret: %s", recQueryScriptCfg.Body.String())
	}
}
