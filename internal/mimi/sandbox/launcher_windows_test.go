package sandbox

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unsafe"

	"idios/internal/mimi/nodecode"
)

// TestMain lets the test binary also be the hostile program inside the sandbox.
func TestMain(m *testing.M) {
	if os.Getenv("IDIOS_PROBE") != "" {
		probe()
		return
	}
	os.Exit(m.Run())
}

func probe() {
	report := func(name string, err error) {
		if err == nil {
			fmt.Printf("%s=ok\n", name)
			return
		}
		fmt.Printf("%s=denied %v\n", name, strings.ReplaceAll(err.Error(), "\n", " "))
	}
	get := func(url string) error {
		client := &http.Client{Timeout: 5 * time.Second}
		response, err := client.Get(url)
		if err == nil {
			response.Body.Close()
		}
		return err
	}
	dial := func(address string) error {
		conn, err := net.DialTimeout("tcp", address, 5*time.Second)
		if err == nil {
			conn.Close()
		}
		return err
	}
	_, err := os.ReadFile(os.Getenv("PROBE_SECRET"))
	report("read-secret", err)
	_, err = os.ReadDir(filepath.Dir(os.Getenv("PROBE_SECRET")))
	report("list-outside", err)
	report("write-outside", os.WriteFile(os.Getenv("PROBE_SECRET")+".new", []byte("x"), 0o600))
	report("write-distribution", os.WriteFile(filepath.Join(filepath.Dir(os.Args[0]), "planted"), []byte("x"), 0o600))
	report("write-home", os.WriteFile("kept", []byte("x"), 0o600))
	report("host-loopback", dial(os.Getenv("PROBE_HOST")))
	report("internet", dial("1.1.1.1:443"))
	report("bridged", get(os.Getenv("PROBE_ALLOWED")))
	if os.Getenv("PROBE_HOST_ENV") == "" && os.Getenv("IDIOS_HOST_SECRET") == "" {
		fmt.Println("host-env=hidden")
	}
	if os.Getenv("IDIOS_PROBE") == "parent" {
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "IDIOS_PROBE=child")
		// An AppContainer may not open NUL, which exec uses for unset handles.
		child.Stdin, child.Stderr = os.Stdin, os.Stderr
		output, err := child.Output()
		report("spawn-child", err)
		for _, line := range strings.Split(string(output), "\n") {
			fmt.Println("child." + line)
		}
	}
	fmt.Println("done")
}

func TestSandboxedProgramCannotEscape(t *testing.T) {
	base := t.TempDir()
	distribution, home := filepath.Join(base, "distribution"), filepath.Join(base, "home")
	for _, directory := range []string{distribution, home, filepath.Join(base, "user")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(base, "user", "secret.txt")
	if err := os.WriteFile(secret, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDIOS_HOST_SECRET", "host-only")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(distribution, "probe.exe")
	copyFile(t, self, program)
	bridge := filepath.Join(distribution, "mimi-bridge.exe")
	if output, err := exec.Command("go", "build", "-o", bridge, "./mimi-bridge").CombinedOutput(); err != nil {
		t.Fatalf("build the bridge: %v\n%s", err, output)
	}

	allowed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer allowed.Close()
	forbidden := httptest.NewServer(http.NotFoundHandler())
	defer forbidden.Close()
	// The controls: from outside, everything the probe tries is reachable.
	if _, err := net.DialTimeout("tcp", forbidden.Listener.Addr().String(), time.Second); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	process, err := Launcher{BridgePath: bridge}.Launch(ctx, nodecode.LaunchSpec{
		BinaryPath: program, WorkingDirectory: home, DistributionRoot: distribution, PrivateHome: home,
		StorePath:  filepath.Join(home, "store"),
		Filesystem: []nodecode.PathAccess{{Path: distribution, ReadOnly: true}, {Path: home, ReadWrite: true}},
		NoHostHome: true, NoHostCredentials: true, NoUnapprovedMounts: true,
		Environment: map[string]string{
			"IDIOS_PROBE": "parent", "PROBE_SECRET": secret, "PROBE_HOST": forbidden.Listener.Addr().String(),
			"PROBE_ALLOWED": allowed.URL, "TEMP": home, "TMP": home,
		},
		AllowedNetworkDestinations: []string{allowed.URL},
		NetworkPolicy:              "loopback-brokers-only",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer process.Kill()
	timer := time.AfterFunc(45*time.Second, func() { _ = process.Kill() })
	defer timer.Stop()

	seen := map[string]string{}
	scanner := bufio.NewScanner(process.Stdout())
	for scanner.Scan() {
		t.Log(scanner.Text())
		if name, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "="); ok {
			seen[name], _, _ = strings.Cut(value, " ")
		} else {
			seen[strings.TrimSpace(scanner.Text())] = "true"
		}
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("probe: %v", err)
	}
	assertNoAppContainerACL(t, distribution)
	assertNoAppContainerACL(t, home)
	for _, prefix := range []string{"", "child."} {
		for name, want := range map[string]string{
			"read-secret": "denied", "list-outside": "denied", "write-outside": "denied", "write-distribution": "denied",
			"host-loopback": "denied", "internet": "denied", "write-home": "ok", "bridged": "ok", "host-env": "hidden",
		} {
			if seen[prefix+name] != want {
				t.Errorf("%s%s = %q, want %q", prefix, name, seen[prefix+name], want)
			}
		}
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	source, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	target, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if _, err := io.Copy(target, source); err != nil {
		t.Fatal(err)
	}
}

func TestLauncherRejectsUnsafeSpecificationsBeforeChangingACLs(t *testing.T) {
	base := t.TempDir()
	distribution := filepath.Join(base, "distribution")
	home := filepath.Join(base, "private-home")
	outside := filepath.Join(base, "outside")
	for _, directory := range []string{distribution, home, outside} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bridge := filepath.Join(distribution, "mimi-bridge.exe")
	binary := filepath.Join(distribution, "nodecode.exe")
	for _, file := range []string{bridge, binary} {
		if err := os.WriteFile(file, []byte("test executable placeholder"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	baseSpec := nodecode.LaunchSpec{
		BinaryPath: binary, WorkingDirectory: home, DistributionRoot: distribution, PrivateHome: home,
		StorePath: filepath.Join(home, "store"),
		Filesystem: []nodecode.PathAccess{
			{Path: distribution, ReadOnly: true},
			{Path: home, ReadWrite: true},
		},
		AllowedNetworkDestinations: []string{"http://127.0.0.1:43170"},
		NetworkPolicy:              "loopback-brokers-only",
		NoHostHome:                 true, NoHostCredentials: true, NoUnapprovedMounts: true,
	}

	t.Run("extra filesystem grant", func(t *testing.T) {
		spec := baseSpec
		spec.Filesystem = append(append([]nodecode.PathAccess{}, baseSpec.Filesystem...), nodecode.PathAccess{Path: outside, ReadOnly: true})
		if _, err := (Launcher{BridgePath: bridge}).Launch(context.Background(), spec); err == nil {
			t.Fatal("launcher accepted an extra host filesystem grant")
		}
	})
	t.Run("external network destination", func(t *testing.T) {
		spec := baseSpec
		spec.AllowedNetworkDestinations = []string{"http://8.8.8.8:443"}
		if _, err := (Launcher{BridgePath: bridge}).Launch(context.Background(), spec); err == nil {
			t.Fatal("launcher accepted an external network destination")
		}
	})

	t.Run("store symlink escape", func(t *testing.T) {
		externalStore := filepath.Join(outside, "nodecode-store.db")
		if err := os.WriteFile(externalStore, []byte("outside"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(home, "store-link")
		if err := os.Symlink(externalStore, link); err != nil {
			t.Skipf("symlink creation is unavailable on this Windows runner: %v", err)
		}
		defer os.Remove(link)
		spec := baseSpec
		spec.StorePath = link
		if _, err := (Launcher{BridgePath: bridge}).Launch(context.Background(), spec); err == nil {
			t.Fatal("launcher accepted a Nodecode store symlink outside the private home")
		}
	})

	t.Run("dangling store symlink", func(t *testing.T) {
		link := filepath.Join(home, "broken-store-link")
		if err := os.Symlink(filepath.Join(outside, "missing-store.db"), link); err != nil {
			t.Skipf("symlink creation is unavailable on this Windows runner: %v", err)
		}
		defer os.Remove(link)
		spec := baseSpec
		spec.StorePath = link
		if _, err := (Launcher{BridgePath: bridge}).Launch(context.Background(), spec); err == nil {
			t.Fatal("launcher accepted a dangling Nodecode store symlink")
		}
	})
}

func assertNoAppContainerACL(t *testing.T, path string) {
	t.Helper()
	icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
	output, err := exec.Command(icacls, path, "/T", "/Q").CombinedOutput()
	if err != nil {
		t.Fatalf("inspect ACLs under %s: %v: %s", path, err, output)
	}
	if regexp.MustCompile(`S-1-15-2(?:-[0-9]+)+`).Match(output) {
		t.Errorf("temporary AppContainer ACE remains under %s:\n%s", path, output)
	}
}

func TestStaleSandboxLeaseRecoversAbandonedACLs(t *testing.T) {
	distribution, home, leaseDir := t.TempDir(), t.TempDir(), t.TempDir()
	sid, profile, err := containerSID()
	if err != nil {
		t.Fatal(err)
	}
	defer freeSid.Call(uintptr(unsafe.Pointer(sid)))
	sidText, err := sid.String()
	if err != nil {
		t.Fatal(err)
	}
	lease, err := createSandboxLeaseAt(leaseDir, profile, sidText, []string{distribution, home})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.release()

	icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
	for _, path := range []string{distribution, home} {
		if output, err := exec.Command(icacls, path, "/grant", "*"+sidText+":(OI)(CI)(RX)", "/T", "/L", "/Q").CombinedOutput(); err != nil {
			lease.release()
			t.Fatalf("grant test AppContainer ACL on %s: %v: %s", path, err, output)
		}
	}

	// A live lease must never be reclaimed by another launch.
	if err := sweepStaleSandboxLeasesAt(leaseDir); err != nil {
		t.Fatalf("sweep while the launch is active: %v", err)
	}
	if _, err := os.Stat(lease.recordPath); err != nil {
		t.Fatalf("active lease record was removed: %v", err)
	}

	// Releasing the process-owned lock simulates an unexpected host exit.
	lease.release()
	if err := sweepStaleSandboxLeasesAt(leaseDir); err != nil {
		t.Fatalf("recover abandoned lease: %v", err)
	}
	assertNoAppContainerACL(t, distribution)
	assertNoAppContainerACL(t, home)
	if _, err := os.Stat(lease.recordPath); !os.IsNotExist(err) {
		t.Fatalf("stale lease record still exists (stat error: %v)", err)
	}
}

func TestValidateGrantTreeRejectsHardLinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(target, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "hardlink.txt")
	if err := os.Link(target, link); err != nil {
		t.Skipf("hard links are unavailable on this Windows runner: %v", err)
	}
	if err := validateGrantTree(root); err == nil {
		t.Fatal("grant tree accepted a hard link to a file outside the tree")
	}
}

func TestValidateGrantTreeRejectsJunctions(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	junction := filepath.Join(root, "redirect")
	quotePowerShell := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	script := "$ErrorActionPreference = 'Stop'; New-Item -ItemType Junction -Path " + quotePowerShell(junction) + " -Target " + quotePowerShell(outside) + " | Out-Null"
	output, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		t.Skipf("directory junction creation is unavailable on this Windows runner: %v: %s", err, output)
	}
	if err := validateGrantTree(root); err == nil {
		t.Fatal("grant tree accepted a junction to a directory outside the tree")
	}
}
