package subscribe

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMediaSubscribeSourceIsolationAndSeasonZeroDelete(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	for _, s := range []struct {
		id     string
		season int
	}{
		{"sub-s0", 0},
		{"sub-s1", 1},
		{"sub-s2", 2},
	} {
		_, err := st.DB().ExecContext(t.Context(), `
			INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, state)
			VALUES (?, '电视剧', 123, 'DemoShow', '2025', ?, 'R')
		`, s.id, s.season)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Non-TMDB source must NOT match or delete TMDB subscription 123.
	delForeign := httptest.NewRecorder()
	mux.ServeHTTP(delForeign, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=bangumi", nil))
	if delForeign.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-TMDB delete, got %d: %s", delForeign.Code, delForeign.Body.String())
	}
	subs, _ := svc.List(t.Context())
	if len(subs) != 3 {
		t.Fatalf("expected all 3 TMDB subscriptions untouched, got %d", len(subs))
	}

	// Invalid negative season must return 400 and delete nothing.
	delBad := httptest.NewRecorder()
	mux.ServeHTTP(delBad, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=themoviedb&season=-1", nil))
	if delBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative season, got %d", delBad.Code)
	}

	// Deleting season=0 must delete ONLY season 0, leaving seasons 1 and 2 intact.
	delS0 := httptest.NewRecorder()
	mux.ServeHTTP(delS0, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/media/123?media_source=themoviedb&season=0", nil))
	if delS0.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting season 0, got %d: %s", delS0.Code, delS0.Body.String())
	}
	subs, _ = svc.List(t.Context())
	if len(subs) != 2 {
		t.Fatalf("expected 2 remaining subscriptions (seasons 1 and 2), got %d", len(subs))
	}
}

func TestSubscriptionOwnershipIsolation(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "own.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authSvc, err := auth.New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	adminUser, _, _ := st.GetUserByName(ctx, "admin")
	alice, err := st.UpsertUser(ctx, store.User{Name: "alice", HashedPassword: adminUser.HashedPassword, IsActive: true, IsSuperuser: false})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := st.UpsertUser(ctx, store.User{Name: "bob", HashedPassword: adminUser.HashedPassword, IsActive: true, IsSuperuser: false})
	if err != nil {
		t.Fatal(err)
	}
	adminTok := authSvc.IssueTokenForUser(adminUser)
	aliceTok := authSvc.IssueTokenForUser(alice)
	bobTok := authSvc.IssueTokenForUser(bob)

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	handler := authSvc.Middleware(mux)

	// Alice creates her own subscription.
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/", strings.NewReader(`{"id":"sub-alice","name":"Alice Show","type":"电视剧","tmdbid":777,"season":1}`))
	createReq.Header.Set("Authorization", "Bearer "+aliceTok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, createReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice create expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Bob cannot read Alice's subscription via detail, list, calendar, or media lookup.
	detailReq := httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/sub-alice", nil)
	detailReq.Header.Set("Authorization", "Bearer "+bobTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, detailReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bob GET detail expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{
		"/api/v1/subscribe/",
		"/api/v1/subscribe/calendar",
		"/api/v1/subscribe/media/777?media_source=themoviedb&season=1",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+bobTok)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bob GET %s expected 200, got %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "sub-alice") {
			t.Fatalf("bob GET %s leaked Alice's subscription: %s", path, rec.Body.String())
		}
	}

	// Alice and Admin can both see Alice's subscription in list and detail.
	for _, tok := range []string{aliceTok, adminTok} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/sub-alice", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alice Show") {
			t.Fatalf("authorized GET detail failed: code=%d body=%s", rec.Code, rec.Body.String())
		}
	}

	// Bob cannot update, toggle status, or delete Alice's subscription.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPut, "/api/v1/subscribe/", `{"id":"sub-alice","name":"Hijacked","type":"电视剧","tmdbid":777,"season":1}`},
		{http.MethodPut, "/api/v1/subscribe/status/sub-alice?state=P", ""},
		{http.MethodDelete, "/api/v1/subscribe/sub-alice", ""},
		{http.MethodDelete, "/api/v1/subscribe/media/777?media_source=themoviedb&season=1", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+bobTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("bob %s %s expected 403, got %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Admin can delete Alice's subscription cleanly.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/sub-alice", nil)
	delReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, delReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin delete expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Mutations must fail closed (500) rather than fail open if DB lookup errors.
	_ = st.Close()
	failSave := httptest.NewRequest(http.MethodPut, "/api/v1/subscribe/", strings.NewReader(`{"id":"sub-any","name":"FailClosed","type":"电视剧","tmdbid":777}`))
	rec = httptest.NewRecorder()
	svc.handleSave(rec, failSave)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("handleSave with closed DB expected 500, got %d", rec.Code)
	}
	failDel := httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/sub-any", nil)
	failDel.SetPathValue("id", "sub-any")
	rec = httptest.NewRecorder()
	svc.handleDelete(rec, failDel)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("handleDelete with closed DB expected 500, got %d", rec.Code)
	}
}
