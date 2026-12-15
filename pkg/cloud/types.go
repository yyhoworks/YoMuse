package cloud

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/netip"
	"strings"
)

// Object is a convenience alias for decoded JSON payloads inside cloud adapters.
type Object = map[string]any

// Account holds one configured cloud drive connection and its mutable secrets.
type Account struct {
	Revision   int64             `json:"revision"`
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Provider   string            `json:"provider"`
	Root       string            `json:"root"`
	Drive      string            `json:"drive"`
	AllowProxy bool              `json:"allow_proxy"`
	Disabled   bool              `json:"disabled"`
	Secrets    map[string]string `json:"secrets,omitempty"`
}

// Entry represents a single file or directory returned by a cloud listing call.
type Entry struct {
	PickCode string `json:"pickcode,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// Media identifies one indexed remote media file for playback resolution or trash.
type Media struct {
	PickCode string `json:"pickcode,omitempty"`
	Legacy   bool   `json:"legacy,omitempty"`
	ID       string `json:"id"`
	Account  string `json:"account"`
	RemoteID string `json:"remote_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
}

// PlaybackTarget describes a resolved upstream playback URL and delivery mode.
type PlaybackTarget struct {
	URL     string
	Headers http.Header
	Mode    string
}

// QuotaUsage reports total and used bytes for a cloud account.
type QuotaUsage struct {
	Total   int64 `json:"total"`
	Used    int64 `json:"used"`
	Checked int64 `json:"checked"`
}

// Clouds defines the shared read, playback-resolve, and recycle-bin contract.
type Clouds interface {
	List(context.Context, string, string) ([]Entry, error)
	Resolve(context.Context, Media) (PlaybackTarget, error)
	// Trash moves one registered cloud file to the provider's recycle bin.
	// It never deletes permanently and never targets folders.
	Trash(context.Context, Media) error
}

// AccountStore persists and loads cloud account credentials for Providers.
type AccountStore interface {
	Account(id string) (Account, error)
	SaveAccount(a Account) error
}

// Observer optionally tracks cloud operations for health/telemetry reporting.
type Observer func(ctx context.Context, accountID, operation string) func(error)

type playbackPriorityKey struct{}
type pan115UserAgentKey struct{}
type expectedAccountRevisionKey struct{}

// ExpectedAccountRevision guards diagnostic calls against concurrent account edits.
type ExpectedAccountRevision struct {
	ID       string
	Revision int64
}

// WithPlaybackPriority marks a context as foreground playback work for AccountGate.
func WithPlaybackPriority(ctx context.Context) context.Context {
	return context.WithValue(ctx, playbackPriorityKey{}, true)
}

// WithPan115UserAgent attaches the caller's User-Agent for 115 UA-bound download links.
func WithPan115UserAgent(ctx context.Context, ua string) context.Context {
	return context.WithValue(ctx, pan115UserAgentKey{}, ua)
}

// WithExpectedAccountRevision requires the loaded account revision to match during With.
func WithExpectedAccountRevision(ctx context.Context, id string, revision int64) context.Context {
	return context.WithValue(ctx, expectedAccountRevisionKey{}, ExpectedAccountRevision{ID: id, Revision: revision})
}

// Pan115UA is the default 115 browser User-Agent used when no caller UA is provided.
const Pan115UA = "Mozilla/5.0 115Browser/27.0.6.7"

// Download115UA returns the effective User-Agent used when requesting a 115 download link.
func Download115UA(ctx context.Context) string {
	var ua string
	if ctx != nil {
		ua, _ = ctx.Value(pan115UserAgentKey{}).(string)
	}
	if ua == "" || len(ua) > 2048 || strings.ContainsAny(ua, "\r\n\x00") {
		return Pan115UA
	}
	return ua
}

// SupportsQuota reports whether provider supports capacity queries.
func SupportsQuota(provider string) bool {
	switch provider {
	case "115", "139", "139old", "quark", "quarktv", "ali":
		return true
	default:
		return false
	}
}

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// IsNonPublicIP reports whether an address must never be dialed for untrusted URLs.
func IsNonPublicIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || sharedAddressSpace.Contains(addr) ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsUnspecified() || addr.IsMulticast()
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
