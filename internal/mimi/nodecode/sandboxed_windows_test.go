package nodecode_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"idios/internal/mimi/nodecode"
	"idios/internal/mimi/sandbox"
)

func init() {
	// The same two turns and restart, with the runtime inside the sandbox.
	nodecode.SetTestRuntime(func(t *testing.T, binary string) *nodecode.RPCEngine {
		distribution := t.TempDir()
		libraries, err := filepath.Glob(filepath.Join(filepath.Dir(binary), "*.dll"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range append(libraries, binary) {
			source, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			target, err := os.Create(filepath.Join(distribution, filepath.Base(path)))
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.Copy(target, source)
			if closeErr := target.Close(); err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
		}
		bridge := filepath.Join(distribution, "mimi-bridge.exe")
		if output, err := exec.Command("go", "build", "-o", bridge, "idios/internal/mimi/sandbox/mimi-bridge").CombinedOutput(); err != nil {
			t.Fatalf("build the bridge: %v\n%s", err, output)
		}
		return &nodecode.RPCEngine{
			BinaryPath: filepath.Join(distribution, filepath.Base(binary)), DistributionRoot: distribution,
			Launcher: sandbox.Launcher{BridgePath: bridge, Stderr: testLog{t}},
		}
	})
}

// testLog shows what the sandboxed runtime printed when a run fails.
type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) {
	l.t.Logf("runtime: %s", p)
	return len(p), nil
}
