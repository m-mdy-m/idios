package desktopnotify

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestNativeNotificationSmoke is opt-in and must run from an interactive desktop session.
// It is deliberately excluded from ordinary/headless CI.
func TestNativeNotificationSmoke(t *testing.T) {
	if os.Getenv("IDIOS_NATIVE_NOTIFICATION_SMOKE") != "1" {
		t.Skip("set IDIOS_NATIVE_NOTIFICATION_SMOKE=1 inside an interactive desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := Send(ctx, "IDIOS desktop notification test", "If this appears, native desktop delivery is working."); err != nil {
		t.Fatal(err)
	}
}
