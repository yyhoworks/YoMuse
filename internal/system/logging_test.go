package system

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLogRingSSEStreamAndDownload(t *testing.T) {
	logs := NewLogRing(100)
	logs.Add("INFO", "yomuse", "service booted")
	_, _ = logs.Write([]byte("2026/12/17 15:00:00 site signin [DemoPT]: ok=true msg=签到成功\n"))

	svc := &Service{logs: logs}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/system/logging", svc.handleLogging)
	mux.HandleFunc("GET /api/v1/system/logging/download/{filename}", svc.handleLoggingDownload)

	// 1. Plain text snapshot mode (length=-1)
	plainRec := httptest.NewRecorder()
	plainReq := httptest.NewRequest(http.MethodGet, "/api/v1/system/logging?length=-1", nil)
	mux.ServeHTTP(plainRec, plainReq)
	if plainRec.Code != http.StatusOK || !strings.Contains(plainRec.Body.String(), "service booted") {
		t.Fatalf("plain snapshot failed: code=%d body=%q", plainRec.Code, plainRec.Body.String())
	}

	// 2. Download endpoint
	dlRec := httptest.NewRecorder()
	dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/system/logging/download/moviepilot.log", nil)
	mux.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || !strings.Contains(dlRec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download failed: code=%d hdr=%q", dlRec.Code, dlRec.Header().Get("Content-Disposition"))
	}

	// 3. SSE live stream mode
	ctx, cancel := context.WithCancel(context.Background())
	sseRec := httptest.NewRecorder()
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/system/logging?logfile=moviepilot.log", nil).WithContext(ctx)
	sseReq.Header.Set("Accept", "text/event-stream")

	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(sseRec, sseReq)
		close(done)
	}()

	time.Sleep(40 * time.Millisecond)
	logs.Add("WARNING", "scheduler", "live sse test event")
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done

	if ct := sseRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	body := sseRec.Body.String()
	if !strings.Contains(body, "data: ") || !strings.Contains(body, "service booted") || !strings.Contains(body, "live sse test event") {
		t.Fatalf("unexpected SSE body: %q", body)
	}
}
