package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestStoreOpenAndSettings(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "yomovie.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if err := st.SetSetting(ctx, "prowlarr_url", "http://192.168.1.10:9696"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	got, ok, err := st.GetSetting(ctx, "prowlarr_url")
	if err != nil || !ok || got != "http://192.168.1.10:9696" {
		t.Fatalf("GetSetting got=(%q,%v,%v)", got, ok, err)
	}
}
