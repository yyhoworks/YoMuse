package transfer

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/yyhoworks/YoMuse/pkg/strm"
)

const watchFileDebounce = 5 * time.Second

// StartDirectoryWatcher launches a real-time fsnotify watcher for all local DirectoryRule entries
// configured with a directory monitor_type ("fast" / "directory" / "folder" / "dir" / "compatibility").
// Files are debounced so large in-progress copies/downloads settle before Organize runs.
func (s *Service) StartDirectoryWatcher(ctx context.Context) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("transfer watcher: init fsnotify failed: %v", err)
		return
	}
	s.watchMu.Lock()
	if s.watcher != nil {
		_ = s.watcher.Close()
	}
	s.watcher = w
	s.watchReloadCh = make(chan struct{}, 1)
	reloadCh := s.watchReloadCh
	s.watchMu.Unlock()

	s.syncWatchedDirs(ctx, w)

	go func() {
		defer w.Close()
		var timersMu sync.Mutex
		timers := map[string]*time.Timer{}
		stopAllTimers := func() {
			timersMu.Lock()
			for k, t := range timers {
				t.Stop()
				delete(timers, k)
			}
			timersMu.Unlock()
		}
		defer stopAllTimers()

		var scheduleFile func(path string, attempt int)
		scheduleFile = func(path string, attempt int) {
			if !strm.IsVideoExt(path) || isSampleMediaFile(filepath.Base(path), path) {
				return
			}
			timersMu.Lock()
			if existing, ok := timers[path]; ok {
				existing.Reset(watchFileDebounce)
			} else {
				p := path
				att := attempt
				timers[p] = time.AfterFunc(watchFileDebounce, func() {
					timersMu.Lock()
					delete(timers, p)
					timersMu.Unlock()
					if ctx.Err() != nil {
						return
					}
					if !isFileStable(ctx, p, 2*time.Second) {
						if att < 20 {
							scheduleFile(p, att+1)
						}
						return
					}
					s.handleWatchedFile(ctx, p)
				})
			}
			timersMu.Unlock()
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-reloadCh:
				s.syncWatchedDirs(ctx, w)
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename) == 0 {
					continue
				}
				info, err := os.Stat(ev.Name)
				if err != nil {
					continue
				}
				if info.IsDir() {
					low := strings.ToLower(filepath.Base(ev.Name))
					if low != "@eadir" && low != "sample" && !strings.HasPrefix(filepath.Base(ev.Name), ".") {
						_ = addDirRecursive(w, ev.Name)
						if files, ferr := collectVideoFiles(ev.Name); ferr == nil {
							for _, f := range files {
								scheduleFile(f, 0)
							}
						}
					}
					continue
				}
				scheduleFile(ev.Name, 0)
			case werr, ok := <-w.Errors:
				if !ok {
					return
				}
				log.Printf("transfer watcher error: %v", werr)
			}
		}
	}()
}

// ReloadDirectoryWatcher refreshes watched paths after Directories settings change.
func (s *Service) ReloadDirectoryWatcher() {
	s.watchMu.Lock()
	ch := s.watchReloadCh
	s.watchMu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Service) syncWatchedDirs(ctx context.Context, w *fsnotify.Watcher) {
	rules := s.loadDirectoryRules(ctx)
	for _, r := range rules {
		if !isDirectoryMonitorType(r.MonitorType) {
			continue
		}
		if info, err := os.Stat(r.SrcPath); err == nil && info.IsDir() {
			if err := addDirRecursive(w, r.SrcPath); err != nil {
				log.Printf("transfer watcher: watch %s failed: %v", r.SrcPath, err)
			}
		}
	}
}

func addDirRecursive(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		name := d.Name()
		low := strings.ToLower(name)
		if p != root && (low == "@eadir" || low == "sample" || low == "extras" || strings.HasPrefix(name, ".")) {
			return filepath.SkipDir
		}
		_ = w.Add(p)
		return nil
	})
}

func isFileStable(ctx context.Context, p string, probeWait time.Duration) bool {
	info1, err := os.Stat(p)
	if err != nil || info1.IsDir() || info1.Size() <= 0 {
		return false
	}
	timer := time.NewTimer(probeWait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
	}
	info2, err := os.Stat(p)
	if err != nil || info2.IsDir() {
		return false
	}
	return info1.Size() == info2.Size() && info1.ModTime().Equal(info2.ModTime())
}

func (s *Service) handleWatchedFile(ctx context.Context, videoPath string) {
	s.autoMu.Lock()
	defer s.autoMu.Unlock()

	if _, err := os.Stat(videoPath); err != nil {
		return
	}
	if s.hasSucceededTransfer(ctx, videoPath) {
		return
	}
	rules := s.loadDirectoryRules(ctx)
	var watchRules []DirectoryRule
	for _, r := range rules {
		if isDirectoryMonitorType(r.MonitorType) {
			watchRules = append(watchRules, r)
		}
	}
	if len(watchRules) == 0 {
		return
	}
	req, ok := s.buildAutoRequest(ctx, watchRules, filepath.Dir(videoPath), "", videoPath)
	if !ok {
		return
	}
	if res, err := s.Organize(ctx, req); err != nil {
		log.Printf("transfer watcher organize failed (%s): %v", filepath.Base(videoPath), err)
	} else if !res.Skipped {
		log.Printf("transfer watcher organized: %s -> %s", filepath.Base(videoPath), res.DestPath)
	}
}
