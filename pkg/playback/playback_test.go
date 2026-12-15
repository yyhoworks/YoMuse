package playback

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

type stubLookup struct {
	acc   cloud.Account
	media cloud.Media
}

func (s stubLookup) Media(id string) (cloud.Media, error) {
	if id != s.media.ID {
		return cloud.Media{}, http.ErrMissingFile
	}
	return s.media, nil
}
func (s stubLookup) Account(id string) (cloud.Account, error) { return s.acc, nil }

type stubClouds struct {
	target cloud.PlaybackTarget
	calls  int
}

func (s *stubClouds) List(context.Context, string, string) ([]cloud.Entry, error) { return nil, nil }
func (s *stubClouds) Resolve(context.Context, cloud.Media) (cloud.PlaybackTarget, error) {
	s.calls++
	return s.target, nil
}
func (s *stubClouds) Trash(context.Context, cloud.Media) error { return nil }

func TestSignatureAndServePlay302(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0xA0 + i)
	}
	id := MediaID("acc-1", "115", "", "998877")
	sig := Signature(key, id)
	if !VerifySignature(key, id, sig) {
		t.Fatalf("signature verify failed")
	}
	if VerifySignature(key, id, sig+"x") {
		t.Fatalf("tampered signature must fail")
	}
	if !ProxyAddressBlocked(net.ParseIP("100.64.0.1")) || !ProxyAddressBlocked(net.ParseIP("127.0.0.1")) {
		t.Fatalf("non-public IPs must be blocked")
	}

	clouds := &stubClouds{target: cloud.PlaybackTarget{URL: "https://cdn.example.test/video.mkv", Mode: "302"}}
	svc := NewService(key, stubLookup{
		acc:   cloud.Account{ID: "acc-1", Provider: "115"},
		media: cloud.Media{ID: id, Account: "acc-1", RemoteID: "998877", Name: "video.mkv"},
	}, clouds)

	// Invalid signature returns 403.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/play/"+id+"?k=bad", nil)
	svc.ServePlay(rec, req, id)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}

	// Valid signature returns 302 Location and caches second call.
	for i := 0; i < 2; i++ {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/play/"+id+"?k="+sig, nil)
		svc.ServePlay(rec, req, id)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://cdn.example.test/video.mkv" {
			t.Fatalf("call %d: expected 302 redirect, got %d %q", i, rec.Code, rec.Header().Get("Location"))
		}
	}
	if clouds.calls != 1 {
		t.Fatalf("expected cached resolve (1 call), got %d", clouds.calls)
	}
}
