package cloud

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestValidate115CookieAndErrors(t *testing.T) {
	c, err := Validate115Cookie("Cookie: UID=1; CID=2; SEID=3")
	if err != nil || c != "UID=1; CID=2; SEID=3" {
		t.Fatalf("expected valid cookie, got c=%q err=%v", c, err)
	}
	if _, err := Validate115Cookie("UID=1; CID=2"); err == nil {
		t.Fatalf("expected missing SEID error")
	}
	he := HTTPError(http.StatusTooManyRequests, "45", time.Now())
	if he.Kind != "rate_limit" || !he.Retryable || he.RetryAfter != 45*time.Second {
		t.Fatalf("unexpected 429 error: %+v", he)
	}
}

func TestAccountGatePriority(t *testing.T) {
	var gate AccountGate
	if err := gate.Acquire(context.Background(), false); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	order := make(chan string, 2)
	bg := make(chan struct{})
	go func() {
		close(bg)
		if err := gate.Acquire(context.Background(), false); err == nil {
			order <- "bg"
			gate.Unlock()
		}
	}()
	<-bg
	time.Sleep(15 * time.Millisecond)
	fg := make(chan struct{})
	go func() {
		close(fg)
		if err := gate.Acquire(context.Background(), true); err == nil {
			order <- "fg"
			gate.Unlock()
		}
	}()
	<-fg
	time.Sleep(15 * time.Millisecond)
	gate.Unlock()

	first := <-order
	second := <-order
	if first != "fg" || second != "bg" {
		t.Fatalf("expected foreground priority, got %s then %s", first, second)
	}
}
