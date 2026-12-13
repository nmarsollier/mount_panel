package deviceconn

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tmpPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "ports.json")
}

func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf strings.Builder
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	fn()
	return buf.String()
}

func TestRememberedEmptyWhenNoFile(t *testing.T) {
	if got := rememberedAt(tmpPath(t), Mount); got != "" {
		t.Fatalf("rememberedAt = %q, want empty", got)
	}
}

func TestRememberRoundTrip(t *testing.T) {
	path := tmpPath(t)
	if err := rememberAt(path, Mount, "COM3"); err != nil {
		t.Fatal(err)
	}
	if got := rememberedAt(path, Mount); got != "COM3" {
		t.Fatalf("rememberedAt = %q, want COM3", got)
	}
}

func TestRememberedPersistsDialInAliasAsIs(t *testing.T) {
	path := tmpPath(t)
	if err := rememberAt(path, Mount, "/dev/tty.usbmodem5"); err != nil {
		t.Fatal(err)
	}
	// A dial-in alias is returned as-is (it is the endpoint that was actually
	// connected), never rewritten to a possibly-nonexistent callout.
	if got := rememberedAt(path, Mount); got != "/dev/tty.usbmodem5" {
		t.Fatalf("rememberedAt = %q, want raw /dev/tty.usbmodem5", got)
	}
}

func TestIndependentDeviceKeys(t *testing.T) {
	path := tmpPath(t)
	for _, d := range []struct{ key, port string }{
		{Mount, "COM1"}, {EAF, "COM2"}, {Fan, "COM3"}, {Amb, "COM4"},
	} {
		if err := rememberAt(path, d.key, d.port); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]string{
		Mount: rememberedAt(path, Mount),
		EAF:   rememberedAt(path, EAF),
		Fan:   rememberedAt(path, Fan),
		Amb:   rememberedAt(path, Amb),
	}
	want := map[string]string{Mount: "COM1", EAF: "COM2", Fan: "COM3", Amb: "COM4"}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("device %s = %q, want %q", k, got[k], w)
		}
	}
}

func TestRememberedEmptyOnMalformedFile(t *testing.T) {
	path := tmpPath(t)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := rememberedAt(path, Mount); got != "" {
		t.Fatalf("rememberedAt on malformed = %q, want empty", got)
	}
}

func TestRememberUnknownDevice(t *testing.T) {
	if err := rememberAt(tmpPath(t), "nope", "COM1"); err == nil {
		t.Fatal("rememberAt(unknown device) = nil, want error")
	}
}

func TestRememberAtSkipsUnchangedWrite(t *testing.T) {
	path := tmpPath(t)
	if err := rememberAt(path, Mount, "COM3"); err != nil {
		t.Fatal(err)
	}
	// Make the directory read-only so any write attempt would fail.
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)

	// Unchanged value: no rewrite, so it succeeds even though writes are blocked.
	if err := rememberAt(path, Mount, "COM3"); err != nil {
		t.Fatalf("unchanged rememberAt = %v, want nil (no rewrite)", err)
	}
	// Changed value: a write is necessary, which fails on the read-only directory.
	if err := rememberAt(path, Mount, "COM7"); err == nil {
		t.Fatal("changed rememberAt on read-only dir = nil, want error")
	}
}

func TestRememberConnectedLogs(t *testing.T) {
	t.Run("saved on first connect", func(t *testing.T) {
		out := captureLog(t, func() {
			rememberConnectedAt(tmpPath(t), "MOUNT", Mount, "COM3", "")
		})
		if !strings.Contains(out, "saved remembered port COM3") {
			t.Fatalf("missing saved message:\n%s", out)
		}
		if strings.Contains(out, "persist remembered port failed") {
			t.Fatalf("unexpected failure message:\n%s", out)
		}
	})

	t.Run("updated after fallback", func(t *testing.T) {
		path := tmpPath(t)
		if err := rememberAt(path, Mount, "COM3"); err != nil {
			t.Fatal(err)
		}
		out := captureLog(t, func() {
			rememberConnectedAt(path, "MOUNT", Mount, "COM7", "COM3")
		})
		if !strings.Contains(out, "updated remembered port COM3 -> COM7") {
			t.Fatalf("missing updated message:\n%s", out)
		}
	})

	t.Run("persist failure reported", func(t *testing.T) {
		// A path whose parent is a regular file makes MkdirAll fail, so the
		// write cannot succeed and the failure must be logged, not swallowed.
		parent := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(parent, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := filepath.Join(parent, "ports.json")
		out := captureLog(t, func() {
			rememberConnectedAt(bad, "MOUNT", Mount, "COM3", "")
		})
		if !strings.Contains(out, "persist remembered port failed") {
			t.Fatalf("missing persist-failure message:\n%s", out)
		}
	})
}
