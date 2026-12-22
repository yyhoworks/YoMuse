package system

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// DatabaseBackupArtifact matches web/src/api/databaseBackup.ts DatabaseBackupArtifact.
type DatabaseBackupArtifact struct {
	Name      string `json:"name"`
	DBType    string `json:"db_type"`
	CreatedAt string `json:"created_at"`
	Size      int64  `json:"size"`
	// Legacy aliases kept for compatibility with existing callers.
	Date string `json:"date,omitempty"`
}

func (s *Service) registerBackupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/database/backups", s.handleDatabaseBackups)
	mux.HandleFunc("POST /api/v1/system/database/backups", s.handleCreateDatabaseBackup)
	mux.HandleFunc("POST /api/v1/system/database/backups/{name}/verify", s.handleVerifyDatabaseBackup)
	mux.HandleFunc("DELETE /api/v1/system/database/backups/{name}", s.handleDeleteDatabaseBackup)
}

func (s *Service) backupsDir() (string, error) {
	if s.store == nil || strings.TrimSpace(s.store.DataDir()) == "" {
		return "", fmt.Errorf("数据库目录未初始化")
	}
	return filepath.Join(s.store.DataDir(), "backups"), nil
}

func safeBackupPath(dir, rawName string) (string, string, error) {
	name := strings.TrimSpace(rawName)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`+"\x00") {
		return "", "", fmt.Errorf("无效的备份文件名")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	target, err := filepath.Abs(filepath.Join(absDir, name))
	if err != nil {
		return "", "", err
	}
	if filepath.Dir(target) != absDir {
		return "", "", fmt.Errorf("非法备份路径")
	}
	return name, target, nil
}

func verifySQLiteFile(ctx context.Context, filePath string) (bool, error) {
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return false, err
	}
	db, err := sql.Open("sqlite", filePath)
	if err != nil {
		return false, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&result); err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(result), "ok"), nil
}

func (s *Service) handleDatabaseBackups(w http.ResponseWriter, _ *http.Request) {
	backupDir, err := s.backupsDir()
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	type backupRow struct {
		art     DatabaseBackupArtifact
		modUnix int64
	}
	rows := make([]backupRow, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		mod := info.ModTime()
		rows = append(rows, backupRow{
			art: DatabaseBackupArtifact{
				Name:      e.Name(),
				DBType:    "sqlite",
				CreatedAt: mod.UTC().Format(time.RFC3339),
				Size:      info.Size(),
				Date:      mod.Format("2006-01-02 15:04:05"),
			},
			modUnix: mod.UnixNano(),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].modUnix > rows[j].modUnix })
	out := make([]DatabaseBackupArtifact, len(rows))
	for i, r := range rows {
		out[i] = r.art
	}
	httpx.OK(w, out)
}

func (s *Service) handleCreateDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	backupDir, err := s.backupsDir()
	if err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, "创建备份目录失败: "+err.Error())
		return
	}
	baseName := fmt.Sprintf("yomuse-%s.db", time.Now().Format("20060102-150405"))
	name, finalPath, err := safeBackupPath(backupDir, baseName)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Ensure uniqueness if triggered twice within the same second.
	for i := 1; i <= 50; i++ {
		if _, serr := os.Stat(finalPath); os.IsNotExist(serr) {
			break
		}
		cand := fmt.Sprintf("yomuse-%s-%d.db", time.Now().Format("20060102-150405"), i)
		name, finalPath, err = safeBackupPath(backupDir, cand)
		if err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	tmpPath := finalPath + ".tmp"
	_ = os.Remove(tmpPath)

	// VACUUM INTO creates a consistent online SQLite snapshot safe under WAL mode.
	escaped := strings.ReplaceAll(filepath.ToSlash(tmpPath), "'", "''")
	if _, err := s.store.DB().ExecContext(r.Context(), fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		_ = os.Remove(tmpPath)
		httpx.Fail(w, http.StatusInternalServerError, "创建数据库快照失败: "+err.Error())
		return
	}
	valid, verr := verifySQLiteFile(r.Context(), tmpPath)
	if verr != nil || !valid {
		_ = os.Remove(tmpPath)
		httpx.Fail(w, http.StatusInternalServerError, "数据库快照完整性校验未通过")
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		httpx.Fail(w, http.StatusInternalServerError, "发布数据库快照失败: "+err.Error())
		return
	}
	info, err := os.Stat(finalPath)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, DatabaseBackupArtifact{
		Name:      name,
		DBType:    "sqlite",
		CreatedAt: info.ModTime().UTC().Format(time.RFC3339),
		Size:      info.Size(),
		Date:      info.ModTime().Format("2006-01-02 15:04:05"),
	})
}

func (s *Service) handleVerifyDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	backupDir, err := s.backupsDir()
	if err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	_, target, err := safeBackupPath(backupDir, decodePathParam(r, "name"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(target); os.IsNotExist(err) {
		httpx.Fail(w, http.StatusNotFound, "未找到该数据库备份文件")
		return
	}
	valid, _ := verifySQLiteFile(r.Context(), target)
	httpx.OK(w, map[string]any{
		"valid":  valid,
		"method": "sqlite_quick_check",
	})
}

func (s *Service) handleDeleteDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	backupDir, err := s.backupsDir()
	if err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	_, target, err := safeBackupPath(backupDir, decodePathParam(r, "name"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.Remove(target); err != nil {
		if os.IsNotExist(err) {
			httpx.Fail(w, http.StatusNotFound, "未找到该数据库备份文件")
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}
