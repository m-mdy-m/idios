//go:build windows

package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

const sandboxLeasePrefix = "idios.mimi."

var sandboxLeaseKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type sandboxLeaseRecord struct {
	Profile string   `json:"profile"`
	SID     string   `json:"sid"`
	Paths   []string `json:"paths"`
}

// sandboxLease keeps an exclusive file handle open for the entire lifetime of
// an AppContainer. Windows releases the handle after a host crash, allowing the
// next launch to distinguish abandoned ACL grants from live sessions.
type sandboxLease struct {
	directory  string
	key        string
	recordPath string
	lockPath   string
	lock       *os.File
	record     sandboxLeaseRecord
}

func sandboxLeaseDirectory() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve the user config directory for sandbox leases: %w", err)
	}
	directory := filepath.Join(config, "IDIOS", "Mimi", "sandbox-leases")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", fmt.Errorf("create the sandbox lease directory: %w", err)
	}
	return directory, nil
}

func createSandboxLease(profile, sid string, paths []string) (*sandboxLease, error) {
	directory, err := sandboxLeaseDirectory()
	if err != nil {
		return nil, err
	}
	return createSandboxLeaseAt(directory, profile, sid, paths)
}

func createSandboxLeaseAt(directory, profile, sid string, paths []string) (*sandboxLease, error) {
	key := strings.TrimPrefix(profile, sandboxLeasePrefix)
	canonicalPaths := make([]string, len(paths))
	for index, path := range paths {
		canonical, err := resolveDirectory(path)
		if err != nil {
			return nil, fmt.Errorf("resolve AppContainer lease path %s: %w", path, err)
		}
		canonicalPaths[index] = canonical
	}
	record := sandboxLeaseRecord{Profile: profile, SID: sid, Paths: canonicalPaths}
	if err := validateSandboxLeaseRecord(key, record); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(directory, key+".lock")
	lock, err := openSandboxLeaseLock(lockPath)
	if err != nil {
		return nil, fmt.Errorf("lock AppContainer lease %s: %w", profile, err)
	}
	lease := &sandboxLease{
		directory:  directory,
		key:        key,
		recordPath: filepath.Join(directory, key+".json"),
		lockPath:   lockPath,
		lock:       lock,
		record:     record,
	}
	encoded, err := json.Marshal(record)
	recordCreated := false
	if err == nil {
		var file *os.File
		file, err = os.OpenFile(lease.recordPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			recordCreated = true
			_, writeErr := file.Write(encoded)
			syncErr := file.Sync()
			closeErr := file.Close()
			err = errors.Join(writeErr, syncErr, closeErr)
		}
	}
	if err != nil {
		if recordCreated {
			if removeErr := os.Remove(lease.recordPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("remove incomplete AppContainer lease record: %w", removeErr))
			}
		}
		lease.release()
		_ = os.Remove(lease.lockPath)
		return nil, fmt.Errorf("persist AppContainer lease %s: %w", profile, err)
	}
	return lease, nil
}

// release unlocks the lease but deliberately keeps its record for the next
// launch to retry cleanup when an ACL or profile operation failed.
func (l *sandboxLease) release() {
	if l == nil || l.lock == nil {
		return
	}
	_ = l.lock.Close()
	l.lock = nil
}

// complete removes the manifest only after ACL and profile cleanup succeeds.
// If removing the manifest fails, the unlocked record remains recoverable.
func (l *sandboxLease) complete() error {
	if l == nil {
		return nil
	}
	var cleanupErrors []error
	if err := os.Remove(l.recordPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("remove sandbox lease record: %w", err))
	}
	l.release()
	if len(cleanupErrors) == 0 {
		if err := os.Remove(l.lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove sandbox lease lock file: %w", err))
		}
	}
	return errors.Join(cleanupErrors...)
}

func openSandboxLeaseLock(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// A zero share mode makes this handle exclusive across all IDIOS processes.
	// The kernel releases it when the owning process exits unexpectedly.
	handle, err := syscall.CreateFile(
		name,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_HIDDEN,
		0,
	)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func sweepStaleSandboxLeases() error {
	directory, err := sandboxLeaseDirectory()
	if err != nil {
		return err
	}
	return sweepStaleSandboxLeasesAt(directory)
}

func sweepStaleSandboxLeasesAt(directory string) error {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list sandbox leases: %w", err)
	}
	var cleanupErrors []error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		key := strings.TrimSuffix(name, ".json")
		if !sandboxLeaseKeyPattern.MatchString(key) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("invalid sandbox lease filename %q", name))
			continue
		}
		lockPath := filepath.Join(directory, key+".lock")
		lock, lockErr := openSandboxLeaseLock(lockPath)
		if errors.Is(lockErr, syscall.Errno(32)) { // ERROR_SHARING_VIOLATION: the launch is still active.
			continue
		}
		if lockErr != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("lock stale sandbox lease %s: %w", key, lockErr))
			continue
		}

		recordPath := filepath.Join(directory, name)
		recordInfo, statErr := os.Lstat(recordPath)
		if errors.Is(statErr, os.ErrNotExist) {
			// Another launcher may have completed this stale lease after our
			// directory snapshot but before we acquired its now-free lock.
			_ = lock.Close()
			continue
		}
		if statErr != nil {
			_ = lock.Close()
			cleanupErrors = append(cleanupErrors, fmt.Errorf("inspect stale sandbox lease %s: %w", key, statErr))
			continue
		}
		if !recordInfo.Mode().IsRegular() || recordInfo.Size() > 64<<10 {
			_ = lock.Close()
			cleanupErrors = append(cleanupErrors, fmt.Errorf("sandbox lease %s is not a regular file within the 64 KiB limit", key))
			continue
		}
		encoded, readErr := os.ReadFile(recordPath)
		var record sandboxLeaseRecord
		if readErr == nil {
			readErr = json.Unmarshal(encoded, &record)
		}
		if readErr == nil {
			readErr = validateSandboxLeaseRecord(key, record)
		}
		if readErr == nil {
			readErr = cleanupSandboxLeaseRecord(record)
		}
		if readErr == nil {
			readErr = os.Remove(recordPath)
		}
		closeErr := lock.Close()
		if readErr == nil && closeErr == nil {
			if removeErr := os.Remove(lockPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				readErr = removeErr
			}
		} else if readErr == nil {
			readErr = closeErr
		}
		if readErr != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("recover stale AppContainer lease %s: %w", key, readErr))
		}
	}
	return errors.Join(cleanupErrors...)
}

func validateSandboxLeaseRecord(key string, record sandboxLeaseRecord) error {
	if !sandboxLeaseKeyPattern.MatchString(key) || record.Profile != sandboxLeasePrefix+key {
		return errors.New("sandbox lease profile name is invalid")
	}
	if !validAppContainerSID(record.SID) {
		return errors.New("sandbox lease SID is invalid")
	}
	if len(record.Paths) != 2 {
		return errors.New("sandbox lease must contain exactly two approved filesystem paths")
	}
	for _, path := range record.Paths {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
			return errors.New("sandbox lease contains a non-canonical filesystem path")
		}
	}
	if sameWindowsPath(record.Paths[0], record.Paths[1]) ||
		insideWindowsPath(record.Paths[0], record.Paths[1]) ||
		insideWindowsPath(record.Paths[1], record.Paths[0]) {
		return errors.New("sandbox lease filesystem paths overlap")
	}
	return nil
}

func validAppContainerSID(value string) bool {
	parts := strings.Split(value, "-")
	if len(parts) < 5 || parts[0] != "S" || parts[1] != "1" || parts[2] != "15" || parts[3] != "2" {
		return false
	}
	for _, part := range parts[4:] {
		value, err := strconv.ParseUint(part, 10, 32)
		if err != nil || value == 0 && part != "0" {
			return false
		}
	}
	return true
}

func cleanupSandboxLeaseRecord(record sandboxLeaseRecord) error {
	for index := len(record.Paths) - 1; index >= 0; index-- {
		path := record.Paths[index]
		canonical, err := resolveDirectory(path)
		if errors.Is(err, os.ErrNotExist) {
			// A deleted grant root has no remaining ACL tree. A dangling
			// reparse point is different: keep the lease for manual recovery.
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				continue
			} else if statErr == nil {
				return fmt.Errorf("recorded ACL path %s exists but cannot be resolved; refusing cleanup", path)
			} else {
				return fmt.Errorf("inspect unresolved ACL path %s: %w", path, statErr)
			}
		}
		if err != nil {
			return fmt.Errorf("resolve recorded ACL path %s: %w", path, err)
		}
		if !sameWindowsPath(canonical, path) {
			return fmt.Errorf("recorded ACL path %s now resolves elsewhere; refusing cleanup", path)
		}
		if err := removeSandboxACL(path, record.SID); err != nil {
			return err
		}
	}
	return deleteAppContainerProfileByName(record.Profile)
}

func removeSandboxACL(path, sid string) error {
	icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
	var output []byte
	var removeErr error
	for attempt := 0; attempt < 2; attempt++ {
		output, removeErr = exec.Command(icacls, path, "/remove:g", "*"+sid, "/T", "/L", "/Q").CombinedOutput()
		if removeErr == nil {
			return nil
		}
	}
	return fmt.Errorf("remove AppContainer SID %s ACL from %s: %w: %s", sid, path, removeErr, output)
}
