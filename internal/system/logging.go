package system

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// LogRing stores recent structured operational logs and fans out live lines to SSE subscribers.
type LogRing struct {
	mu    sync.Mutex
	lines []string
	cap   int
	subs  map[chan string]struct{}
}

// NewLogRing creates a bounded ring buffer with live subscriber fan-out.
func NewLogRing(capacity int) *LogRing {
	if capacity <= 0 {
		capacity = 800
	}
	return &LogRing{
		cap:   capacity,
		lines: make([]string, 0, capacity),
		subs:  map[chan string]struct{}{},
	}
}

// Add appends a structured log entry matching LoggingView's timestamp-first parser.
func (l *LogRing) Add(level, module, msg string) {
	lvl := strings.ToUpper(strings.TrimSpace(level))
	if lvl == "" {
		lvl = "INFO"
	}
	mod := strings.TrimSpace(module)
	if mod == "" {
		mod = "yomuse"
	}
	cleanMsg := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(msg, "\r\n", " "), "\n", " "))
	if cleanMsg == "" {
		return
	}
	entry := fmt.Sprintf("%s [%s] [YOMUSE] %s - %s", time.Now().Format("2006-01-02 15:04:05"), lvl, mod, cleanMsg)
	l.appendLine(entry)
}

// Write implements io.Writer so Go standard log output mirrors cleanly into the realtime log stream.
func (l *LogRing) Write(p []byte) (int, error) {
	raw := strings.ReplaceAll(string(p), "\r\n", "\n")
	for _, line := range strings.Split(raw, "\n") {
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		// Strip standard Go log prefix ("2026/01/02 15:04:05 ") if present.
		if len(text) > 20 && text[4] == '/' && text[7] == '/' && text[10] == ' ' && text[13] == ':' && text[16] == ':' {
			text = strings.TrimSpace(text[20:])
		}
		if text == "" {
			continue
		}
		lower := strings.ToLower(text)
		level := "INFO"
		switch {
		case strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(text, "失败"):
			level = "ERROR"
		case strings.Contains(lower, "warn") || strings.Contains(text, "警告"):
			level = "WARNING"
		}
		l.Add(level, "core", text)
	}
	return len(p), nil
}

func (l *LogRing) appendLine(entry string) {
	l.mu.Lock()
	if len(l.lines) >= l.cap {
		l.lines = append(l.lines[1:], entry)
	} else {
		l.lines = append(l.lines, entry)
	}
	for ch := range l.subs {
		select {
		case ch <- entry:
		default:
			// Drop for congested client rather than blocking operational callers.
		}
	}
	l.mu.Unlock()
}

// Snapshot returns up to limit trailing log lines.
func (l *LogRing) Snapshot(limit int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit >= len(l.lines) {
		out := make([]string, len(l.lines))
		copy(out, l.lines)
		return out
	}
	out := make([]string, limit)
	copy(out, l.lines[len(l.lines)-limit:])
	return out
}

// Subscribe atomically returns historical lines and a live channel for subsequent lines.
func (l *LogRing) Subscribe(limit int) ([]string, <-chan string, func()) {
	ch := make(chan string, 128)
	l.mu.Lock()
	var snap []string
	if limit <= 0 || limit >= len(l.lines) {
		snap = make([]string, len(l.lines))
		copy(snap, l.lines)
	} else {
		snap = make([]string, limit)
		copy(snap, l.lines[len(l.lines)-limit:])
	}
	l.subs[ch] = struct{}{}
	l.mu.Unlock()

	cancel := func() {
		l.mu.Lock()
		if _, ok := l.subs[ch]; ok {
			delete(l.subs, ch)
			close(ch)
		}
		l.mu.Unlock()
	}
	return snap, ch, cancel
}

func (s *Service) handleLogging(w http.ResponseWriter, r *http.Request) {
	lengthParam := strings.TrimSpace(r.URL.Query().Get("length"))
	accept := strings.ToLower(r.Header.Get("Accept"))
	wantsSSE := lengthParam != "-1" && (strings.Contains(accept, "text/event-stream") || r.URL.Query().Get("logfile") != "")

	if !wantsSSE {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Join(s.logs.Snapshot(500), "\n")))
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(strings.Join(s.logs.Snapshot(300), "\n")))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	snap, ch, unsubscribe := s.logs.Subscribe(300)
	defer unsubscribe()

	rc := http.NewResponseController(w)
	writeSSE := func(payload string) error {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprint(w, payload); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	var initBuf strings.Builder
	for _, line := range snap {
		initBuf.WriteString("data: ")
		initBuf.WriteString(line)
		initBuf.WriteString("\n\n")
	}
	if initBuf.Len() > 0 {
		if err := writeSSE(initBuf.String()); err != nil {
			return
		}
	} else {
		flusher.Flush()
	}

	var svcDone <-chan struct{}
	if s.svcCtx != nil {
		svcDone = s.svcCtx.Done()
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-svcDone:
			return
		case line, open := <-ch:
			if !open {
				return
			}
			if err := writeSSE("data: " + line + "\n\n"); err != nil {
				return
			}
		case <-heartbeat.C:
			if err := writeSSE(": ping\n\n"); err != nil {
				return
			}
		}
	}
}

func (s *Service) handleLoggingDownload(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="yomuse.log"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(strings.Join(s.logs.Snapshot(1000), "\n")))
}
