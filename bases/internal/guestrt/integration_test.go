package guestrt

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"bases/internal/incus"
)

// TestIntegrationLifecycle exercises the real runtime. It needs root, the
// ip/unshare/nsenter/mount tools and an image at $BASES_GUESTRT_ROOT/images/alpine,
// so it only runs inside the guest with BASES_GUESTRT_IT=1
// (spikes/guest/guestrt-it.sh). BASES_GUESTRT_INIT names the bases binary.
func TestIntegrationLifecycle(t *testing.T) {
	t.Parallel()
	if os.Getenv("BASES_GUESTRT_IT") != "1" {
		t.Skip("set BASES_GUESTRT_IT=1 to run (root, inside the guest)")
	}
	rt := New(os.Getenv("BASES_GUESTRT_ROOT"), os.Getenv("BASES_GUESTRT_INIT"))
	rt.StopTimeout = 3 * time.Second
	ctx := context.Background()
	step := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	dataDir := t.TempDir()
	step("write data", os.WriteFile(dataDir+"/hello.txt", []byte("from-host\n"), 0o644))

	for _, n := range []string{"one", "two"} {
		step("create "+n, rt.Create(ctx, n, "ubuntu:24.04"))
		step("env "+n, rt.SetEnv(ctx, n, map[string]string{"WHO": n}))
		step("disk "+n, rt.AddDisk(ctx, n, n+"-data", dataDir, "/var/lib/bases/"+n+"/data"))
		step("apps "+n, rt.AddDisk(ctx, n, "apps", os.Getenv("BASES_GUESTRT_APPS"), "/opt/apps"))
		step("start "+n, rt.Start(ctx, n))
		// Right after Start, Exec must already be inside the container root
		// (the guest root has /usr/local/bin/bases; the image does not).
		if _, _, c, err := rt.Exec(ctx, n, []string{"test", "!", "-e", "/usr/local/bin/bases"}); err != nil || c != 0 {
			t.Fatalf("exec right after start of %s ran outside the container (code %d, %v)", n, c, err)
		}
	}
	out, errOut, code, err := rt.Exec(ctx, "one", []string{"sh", "-c", `echo "$WHO $(hostname) $$"; cat /var/lib/bases/one/data/hello.txt; cat /etc/alpine-release`})
	step("exec", err)
	t.Logf("exec: code=%d out=%q err=%q", code, out, errOut)
	if code != 0 || !strings.HasPrefix(out, "one one ") || !strings.Contains(out, "from-host") {
		t.Fatalf("unexpected exec result code=%d out=%q err=%q", code, out, errOut)
	}
	_, _, code, err = rt.Exec(ctx, "one", []string{"sh", "-c", "exit 3"})
	if err != nil || code != 3 {
		t.Fatalf("exit code = %d, %v; want 3", code, err)
	}

	// Background servers on the same port in both containers, started like
	// lifecycle's start task (nohup ... &), must outlive the Exec.
	for _, n := range []string{"one", "two"} {
		_, e, c, err := rt.Exec(ctx, n, []string{"sh", "-c", `mkdir -p /srv/www && printf "# %s\\n" "$WHO" > /srv/www/index.md && nohup /opt/apps/marki --docs /srv/www --port 3000 > /var/log/bases-start.log 2>&1 &` + "\nexit 0"})
		if err != nil || c != 0 {
			t.Fatalf("start server in %s: %d %v %s", n, c, err, e)
		}
	}
	time.Sleep(500 * time.Millisecond)
	for _, n := range []string{"one", "two"} {
		ip, err := rt.WaitForIP(ctx, n, time.Second)
		step("ip "+n, err)
		body := httpGet(t, "http://"+ip+":3000/")
		if !strings.Contains(body, "<title>"+n+" — Marki") {
			t.Fatalf("%s at %s served %q", n, ip, body)
		}
	}

	// A file written in the container is readable from outside (ReadFile).
	_, _, _, err = rt.Exec(ctx, "one", []string{"sh", "-c", "echo log-line > /var/log/test.log"})
	step("write log", err)
	b, err := rt.ReadFile("one", "/var/log/test.log")
	if err != nil || strings.TrimSpace(string(b)) != "log-line" {
		t.Fatalf("ReadFile = %q, %v", b, err)
	}

	// Stop/start keeps the writable layer; the server is gone after stop.
	step("stop one", rt.Stop(ctx, "one", false))
	if st, _ := rt.State(ctx, "one"); st != StatusStopped {
		t.Fatalf("state after stop = %s", st)
	}
	step("start one again", rt.Start(ctx, "one"))
	b, err = rt.ReadFile("one", "/srv/www/index.md")
	if err != nil || strings.TrimSpace(string(b)) != "# one" {
		t.Fatalf("upper layer lost across restart: %q %v", b, err)
	}

	for _, n := range []string{"one", "two"} {
		step("stop "+n, rt.Stop(ctx, n, true))
		step("destroy "+n, rt.Destroy(ctx, n))
	}
	if err := rt.Destroy(ctx, "one"); !incus.IsContainerNotFound(err) {
		t.Fatalf("destroy twice: %v", err)
	}
}

func httpGet(t *testing.T, url string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
