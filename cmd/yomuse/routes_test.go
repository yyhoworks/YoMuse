package main

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/cloudstrm"
	"github.com/yyhoworks/YoMuse/internal/dashboard"
	"github.com/yyhoworks/YoMuse/internal/discover"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/filemgr"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/migrate"
	"github.com/yyhoworks/YoMuse/internal/notify"
	"github.com/yyhoworks/YoMuse/internal/site"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/subscribe"
	"github.com/yyhoworks/YoMuse/internal/system"
	"github.com/yyhoworks/YoMuse/internal/toolbox"
	"github.com/yyhoworks/YoMuse/internal/transfer"
)

// TestAllServiceRoutesRegisterWithoutConflict ensures no two packages register conflicting http.ServeMux patterns.
func TestAllServiceRoutesRegisterWithoutConflict(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	authSvc, err := auth.New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	sysSvc := system.New(ctx, st, nil, "test", system.NewLogRing(10))
	notifySvc := notify.New(st)
	dlSvc := downloader.New(st)
	siteSvc := site.New(st)
	idxSvc := indexer.New(st, nil)
	discSvc := discover.New(st, nil, sysSvc.CacheKey, nil)
	subSvc := subscribe.New(st, idxSvc, dlSvc)
	trSvc := transfer.New(st, nil, notifySvc, sysSvc.CacheKey)
	cloudSvc, err := cloudstrm.New(st, "http://127.0.0.1:8798")
	if err != nil {
		t.Fatalf("cloudstrm.New: %v", err)
	}
	tbSvc := toolbox.New(st, sysSvc)
	fmSvc := filemgr.New(st, cloudSvc)
	dashSvc := dashboard.New(st, sysSvc, dlSvc.Stats)

	mux := http.NewServeMux()
	authSvc.RegisterRoutes(mux)
	sysSvc.RegisterRoutes(mux)
	dashSvc.RegisterRoutes(mux)
	discSvc.RegisterRoutes(mux)
	idxSvc.RegisterRoutes(mux)
	siteSvc.RegisterRoutes(mux)
	subSvc.RegisterRoutes(mux)
	dlSvc.RegisterRoutes(mux)
	trSvc.RegisterRoutes(mux)
	trSvc.RegisterAutoRoutes(mux)
	fmSvc.RegisterRoutes(mux)
	cloudSvc.RegisterRoutes(mux)
	tbSvc.RegisterRoutes(mux)
	migrate.NewService(st, cloudSvc.BaseURL, cloudSvc.PlayKey, cloudSvc.ReloadPlayKey, nil).RegisterRoutes(mux)
}
