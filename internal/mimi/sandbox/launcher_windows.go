package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"idios/internal/mimi/nodecode"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	userenv  = syscall.NewLazyDLL("userenv.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	createAppContainerProfile = userenv.NewProc("CreateAppContainerProfile")
	deleteAppContainerProfile = userenv.NewProc("DeleteAppContainerProfile")
	freeSid                   = advapi32.NewProc("FreeSid")
	initializeAttributeList   = kernel32.NewProc("InitializeProcThreadAttributeList")
	updateAttribute           = kernel32.NewProc("UpdateProcThreadAttribute")
	deleteAttributeList       = kernel32.NewProc("DeleteProcThreadAttributeList")
	createProcess             = kernel32.NewProc("CreateProcessW")
	createJobObject           = kernel32.NewProc("CreateJobObjectW")
	setInformationJobObject   = kernel32.NewProc("SetInformationJobObject")
	terminateJobObject        = kernel32.NewProc("TerminateJobObject")
)

const (
	attributeHandleList           = 0x00020002
	attributeSecurityCapabilities = 0x00020009
	attributeJobList              = 0x0002000D

	extendedStartupInfo = 0x00080000
	unicodeEnvironment  = 0x00000400
	createNoWindow      = 0x08000000

	jobExtendedLimitInformation = 9
	limitActiveProcess          = 0x00000008
	limitJobMemory              = 0x00000200
	limitDieOnException         = 0x00000400
	limitKillOnClose            = 0x00002000

	maxProcesses = 64
	maxJobMemory = 8 << 30
)

type securityCapabilities struct {
	appContainerSid *syscall.SID
	capabilities    uintptr // none: no network capability is ever granted
	count, reserved uint32
}

type startupInfoEx struct {
	syscall.StartupInfo
	attributes unsafe.Pointer
}

type extendedLimits struct {
	perProcessUserTime, perJobUserTime   int64
	limitFlags                           uint32
	minWorkingSet, maxWorkingSet         uintptr
	activeProcessLimit                   uint32
	affinity                             uintptr
	priorityClass, schedulingClass       uint32
	ioCounters                           [6]uint64
	processMemoryLimit, jobMemoryLimit   uintptr
	peakProcessMemory, peakJobMemoryUsed uintptr
}

// Launcher starts the runtime in an AppContainer that holds no capability, so
// it has no network and can open only what is granted to its own identity.
type Launcher struct {
	// BridgePath is the mimi-bridge executable inside the distribution.
	BridgePath string
	// Stderr receives what the sandboxed processes report; nil discards it.
	Stderr io.Writer
}

func noInherit(handle uintptr) {
	_ = syscall.SetHandleInformation(syscall.Handle(handle), syscall.HANDLE_FLAG_INHERIT, 0)
}

// Launch implements nodecode.SandboxLauncher. Any failure leaves nothing running.
func (l Launcher) Launch(ctx context.Context, spec nodecode.LaunchSpec) (_ nodecode.Process, launchErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if spec.NetworkPolicy != "loopback-brokers-only" || spec.RawWorkspaceMounted ||
		!spec.NoHostHome || !spec.NoHostCredentials || !spec.NoUnapprovedMounts || l.BridgePath == "" {
		return nil, errors.New("launch specification is not one this sandbox can enforce")
	}

	// Resolve every executable and directory before changing ACLs. The launcher
	// accepts exactly two filesystem grants: read-only distribution and the
	// private, read/write Nodecode home.
	root, err := resolveDirectory(spec.DistributionRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve the distribution: %w", err)
	}
	home, err := resolveDirectory(spec.PrivateHome)
	if err != nil {
		return nil, fmt.Errorf("resolve the private Nodecode home: %w", err)
	}
	if sameWindowsPath(root, home) || insideWindowsPath(root, home) || insideWindowsPath(home, root) {
		return nil, errors.New("the private Nodecode home must be separate from the distribution")
	}
	bridge, err := resolveFile(l.BridgePath)
	if err != nil {
		return nil, fmt.Errorf("resolve the sandbox bridge: %w", err)
	}
	binary, err := resolveFile(spec.BinaryPath)
	if err != nil {
		return nil, fmt.Errorf("resolve the Nodecode executable: %w", err)
	}
	if !insideWindowsPath(root, bridge) || !insideWindowsPath(root, binary) {
		return nil, errors.New("the bridge and Nodecode executable must be inside the pinned distribution")
	}
	working, err := resolveDirectory(spec.WorkingDirectory)
	if err != nil {
		return nil, fmt.Errorf("resolve the working directory: %w", err)
	}
	if !sameWindowsPath(home, working) && !insideWindowsPath(home, working) {
		return nil, errors.New("the working directory must be inside the private Nodecode home")
	}
	storePath, err := filepath.Abs(filepath.Clean(spec.StorePath))
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode store path: %w", err)
	}
	storeParent, err := filepath.EvalSymlinks(filepath.Dir(storePath))
	if err != nil {
		return nil, fmt.Errorf("resolve Nodecode store directory: %w", err)
	}
	storePath = filepath.Join(storeParent, filepath.Base(storePath))
	if _, statErr := os.Lstat(storePath); statErr == nil {
		// If the store already exists, resolve it strictly. In particular,
		// reject dangling symlinks instead of treating them as a new in-home file.
		resolved, resolveErr := filepath.EvalSymlinks(storePath)
		if resolveErr != nil {
			return nil, fmt.Errorf("resolve existing Nodecode store path: %w", resolveErr)
		}
		storePath = resolved
	} else if !os.IsNotExist(statErr) {
		return nil, fmt.Errorf("inspect Nodecode store path: %w", statErr)
	}
	if !insideWindowsPath(home, storePath) {
		return nil, errors.New("Nodecode store must be inside its private home")
	}

	filesystem := make([]nodecode.PathAccess, 0, len(spec.Filesystem))
	if len(spec.Filesystem) != 2 {
		return nil, errors.New("sandbox requires exactly the distribution and private-home filesystem grants")
	}
	seenDistribution, seenHome := false, false
	for _, access := range spec.Filesystem {
		path, err := resolveDirectory(access.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve sandbox filesystem grant: %w", err)
		}
		switch {
		case sameWindowsPath(path, root) && access.ReadOnly && !access.ReadWrite && !seenDistribution:
			seenDistribution = true
			filesystem = append(filesystem, nodecode.PathAccess{Path: root, ReadOnly: true})
		case sameWindowsPath(path, home) && access.ReadWrite && !access.ReadOnly && !seenHome:
			seenHome = true
			filesystem = append(filesystem, nodecode.PathAccess{Path: home, ReadWrite: true})
		default:
			return nil, fmt.Errorf("sandbox filesystem grant %q is outside the approved distribution/private-home policy", access.Path)
		}
	}
	if !seenDistribution || !seenHome {
		return nil, errors.New("sandbox filesystem grants are incomplete")
	}
	if err := validateGrantTree(root); err != nil {
		return nil, fmt.Errorf("validate Nodecode distribution tree: %w", err)
	}
	if err := validateGrantTree(home); err != nil {
		return nil, fmt.Errorf("validate private Nodecode home tree: %w", err)
	}

	for name, value := range spec.Environment {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "=\x00") || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("invalid sandbox environment entry %q", name)
		}
		switch strings.ToUpper(name) {
		case "SYSTEMROOT", "PATH", "USERPROFILE", "APPDATA", "LOCALAPPDATA":
			return nil, fmt.Errorf("sandbox environment cannot override reserved variable %q", name)
		}
	}
	if len(spec.AllowedNetworkDestinations) > 256 {
		return nil, errors.New("sandbox supports at most 256 loopback destinations")
	}
	var targets, origins []string
	for _, origin := range spec.AllowedNetworkDestinations {
		target, err := normalizeLoopbackOrigin(origin)
		if err != nil {
			return nil, fmt.Errorf("allowed destination %q: %w", origin, err)
		}
		targets, origins = append(targets, target), append(origins, origin)
	}

	// Reclaim ACLs left by a host crash before creating another AppContainer.
	// Active launches hold an exclusive lease lock and are skipped.
	if err := sweepStaleSandboxLeases(); err != nil {
		return nil, fmt.Errorf("recover abandoned Windows sandbox leases: %w", err)
	}

	spec.DistributionRoot = root
	spec.PrivateHome = home
	spec.BinaryPath = binary
	spec.WorkingDirectory = working
	spec.StorePath = storePath
	spec.Filesystem = filesystem

	sid, profileName, err := containerSID()
	if err != nil {
		return nil, err
	}
	defer freeSid.Call(uintptr(unsafe.Pointer(sid)))
	sidText, err := sid.String()
	if err != nil {
		deleteErr := deleteAppContainerProfileByName(profileName)
		return nil, errors.Join(err, deleteErr)
	}

	// Persist the SID and canonical grant roots before the first ACL change.
	// The exclusive lock remains open until cleanup has completed.
	lease, err := createSandboxLease(profileName, sidText, []string{root, home})
	if err != nil {
		deleteErr := deleteAppContainerProfileByName(profileName)
		return nil, errors.Join(fmt.Errorf("create AppContainer recovery lease: %w", err), deleteErr)
	}

	// AppContainer identities are unique per launch. That makes removing the
	// grant safe: this SID cannot have been present in the user's ACL before
	// this run, even when two Mimi sessions share the same private home.
	grantedPaths := make([]string, 0, len(spec.Filesystem))
	cleanup := func() error {
		var cleanupErrors []error
		for index := len(grantedPaths) - 1; index >= 0; index-- {
			if removeErr := removeSandboxACL(grantedPaths[index], sidText); removeErr != nil {
				cleanupErrors = append(cleanupErrors, removeErr)
			}
		}
		// Keep the manifest and profile if cleanup is incomplete. A later
		// launch will retry after this lease lock has been released.
		if len(cleanupErrors) != 0 {
			lease.release()
			return fmt.Errorf("AppContainer profile %s cleanup is incomplete: %w", profileName, errors.Join(cleanupErrors...))
		}
		if err := deleteAppContainerProfileByName(profileName); err != nil {
			lease.release()
			return fmt.Errorf("AppContainer profile %s cleanup failed: %w", profileName, err)
		}
		if err := lease.complete(); err != nil {
			return fmt.Errorf("complete AppContainer lease cleanup for %s: %w", profileName, err)
		}
		return nil
	}
	ownershipTransferred := false
	defer func() {
		if !ownershipTransferred {
			launchErr = errors.Join(launchErr, cleanup())
		}
	}()

	for _, access := range spec.Filesystem {
		rights := "(OI)(CI)(RX)"
		if access.ReadWrite {
			rights = "(OI)(CI)(M)"
		}
		icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
		// Record before invoking icacls: /T may have applied the ACE to some
		// descendants before returning an error.
		grantedPaths = append(grantedPaths, access.Path)
		if output, err := exec.CommandContext(ctx, icacls, access.Path, "/grant", "*"+sidText+":"+rights, "/T", "/L", "/Q").CombinedOutput(); err != nil {
			return nil, fmt.Errorf("grant the sandbox access to %s: %w: %s", access.Path, err, output)
		}
	}
	stderr := l.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	process, err := start(sid, bridge, targets, origins, spec, stderr)
	if err != nil {
		return nil, err
	}
	windowsSandboxProcess, ok := process.(*windowsProcess)
	if !ok {
		_ = process.Kill()
		return nil, errors.New("Windows launcher created an unexpected process type")
	}
	windowsSandboxProcess.cleanup = cleanup
	ownershipTransferred = true
	return process, nil
}

const maxGrantTreeEntries = 100000

// validateGrantTree prevents a recursive ACL grant from crossing a directory
// reparse point or from granting access to the target of an in-tree hard link.
func validateGrantTree(root string) error {
	entries := 0
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entries++
		if entries > maxGrantTreeEntries {
			return fmt.Errorf("grant tree exceeds %d entries", maxGrantTreeEntries)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
		if !ok {
			return fmt.Errorf("cannot inspect Windows file attributes for %s", path)
		}
		if attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("reparse point is not allowed in an ACL grant tree: %s", path)
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular file is not allowed in an ACL grant tree: %s", path)
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		var details syscall.ByHandleFileInformation
		infoErr := syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &details)
		closeErr := file.Close()
		if infoErr != nil {
			return fmt.Errorf("inspect hard-link count for %s: %w", path, infoErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close file inspected for ACL grant: %w", closeErr)
		}
		if details.NumberOfLinks != 1 {
			return fmt.Errorf("hard-linked file is not allowed in an ACL grant tree: %s has %d links", path, details.NumberOfLinks)
		}
		return nil
	})
}

func resolveDirectory(path string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path is not a directory")
	}
	return canonical, nil
}

func resolveFile(path string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("path is not a regular file")
	}
	return canonical, nil
}

func sameWindowsPath(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func insideWindowsPath(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == "." || filepath.IsAbs(relative) || !filepath.IsLocal(relative) {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// containerSID creates a fresh AppContainer identity for one sandbox launch.
func containerSID() (*syscall.SID, string, error) {
	// Never reuse a previous SID: Launch removes this identity's ACL entries
	// and deletes its profile when its process tree exits.
	for attempt := 0; attempt < 4; attempt++ {
		random := make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			return nil, "", fmt.Errorf("create a unique AppContainer identity: %w", err)
		}
		profileName := "idios.mimi." + hex.EncodeToString(random)
		name, err := syscall.UTF16PtrFromString(profileName)
		if err != nil {
			return nil, "", err
		}
		var sid *syscall.SID
		result, _, _ := createAppContainerProfile.Call(
			uintptr(unsafe.Pointer(name)),
			uintptr(unsafe.Pointer(name)),
			uintptr(unsafe.Pointer(name)),
			0, 0,
			uintptr(unsafe.Pointer(&sid)),
		)
		if uint32(result) == 0x800700B7 { // random profile name already exists; choose a fresh one.
			continue
		}
		if uint32(result) != 0 {
			return nil, "", fmt.Errorf("create the AppContainer profile: HRESULT 0x%08x", uint32(result))
		}
		if sid == nil {
			cleanupErr := deleteAppContainerProfileByName(profileName)
			return nil, "", errors.Join(errors.New("create the AppContainer profile: Windows returned no SID"), cleanupErr)
		}
		return sid, profileName, nil
	}
	return nil, "", errors.New("could not allocate a unique AppContainer profile after repeated name collisions")
}

func deleteAppContainerProfileByName(profileName string) error {
	name, err := syscall.UTF16PtrFromString(profileName)
	if err != nil {
		return err
	}
	var lastErr error
	// DeleteAppContainerProfile documents that a failed call leaves profile
	// state undetermined and recommends calling it again to complete cleanup.
	for attempt := 0; attempt < 2; attempt++ {
		result, _, _ := deleteAppContainerProfile.Call(uintptr(unsafe.Pointer(name)))
		if int32(result) >= 0 || uint32(result) == 0x80070002 { // Missing profiles are already clean.
			return nil
		}
		lastErr = fmt.Errorf("delete AppContainer profile: HRESULT 0x%08x", uint32(result))
	}
	return lastErr
}

func start(sid *syscall.SID, bridge string, targets, origins []string, spec nodecode.LaunchSpec, stderr io.Writer) (_ nodecode.Process, err error) {
	var parent, child []*os.File
	defer func() {
		for _, file := range child {
			_ = file.Close()
		}
		if err != nil {
			for _, file := range parent {
				_ = file.Close()
			}
		}
	}()
	// pipe returns both ends; only the child's is made inheritable.
	pipe := func(childReads bool) (ours, theirs *os.File, err error) {
		read, write, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		ours, theirs = read, write
		if childReads {
			ours, theirs = write, read
		}
		parent, child = append(parent, ours), append(child, theirs)
		return ours, theirs, syscall.SetHandleInformation(syscall.Handle(theirs.Fd()), syscall.HANDLE_FLAG_INHERIT, syscall.HANDLE_FLAG_INHERIT)
	}
	var ours, theirs [5]*os.File // stdin, stdout, stderr, bridge up, bridge down
	for i, childReads := range []bool{true, false, false, false, true} {
		if ours[i], theirs[i], err = pipe(childReads); err != nil {
			return nil, err
		}
	}

	job, _, callErr := createJobObject.Call(0, 0)
	if job == 0 {
		return nil, fmt.Errorf("create job object: %w", callErr)
	}
	defer func() {
		if err != nil {
			_ = syscall.CloseHandle(syscall.Handle(job))
		}
	}()
	limits := extendedLimits{
		limitFlags:         limitActiveProcess | limitJobMemory | limitDieOnException | limitKillOnClose,
		activeProcessLimit: maxProcesses,
		jobMemoryLimit:     maxJobMemory,
	}
	if ok, _, callErr := setInformationJobObject.Call(job, jobExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		return nil, fmt.Errorf("limit job object: %w", callErr)
	}

	var size uintptr
	initializeAttributeList.Call(0, 3, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return nil, errors.New("cannot size the process attribute list")
	}
	buffer := make([]byte, size)
	attributes := unsafe.Pointer(&buffer[0])
	if ok, _, callErr := initializeAttributeList.Call(uintptr(attributes), 3, 0, uintptr(unsafe.Pointer(&size))); ok == 0 {
		return nil, fmt.Errorf("initialize process attributes: %w", callErr)
	}
	defer deleteAttributeList.Call(uintptr(attributes))
	capabilities := securityCapabilities{appContainerSid: sid}
	handles := make([]syscall.Handle, len(theirs))
	for i, file := range theirs {
		handles[i] = syscall.Handle(file.Fd())
	}
	jobs := []syscall.Handle{syscall.Handle(job)}
	for _, attribute := range []struct {
		key   uintptr
		value unsafe.Pointer
		size  uintptr
	}{
		{attributeSecurityCapabilities, unsafe.Pointer(&capabilities), unsafe.Sizeof(capabilities)},
		{attributeHandleList, unsafe.Pointer(&handles[0]), uintptr(len(handles)) * unsafe.Sizeof(handles[0])},
		// In the job from the first instruction, so nothing can slip out of it.
		{attributeJobList, unsafe.Pointer(&jobs[0]), unsafe.Sizeof(jobs[0])},
	} {
		if ok, _, callErr := updateAttribute.Call(uintptr(attributes), 0, attribute.key,
			uintptr(attribute.value), attribute.size, 0, 0); ok == 0 {
			return nil, fmt.Errorf("set process attribute %#x: %w", attribute.key, callErr)
		}
	}

	arguments := []string{bridge, strconv.FormatUint(uint64(handles[3]), 10), strconv.FormatUint(uint64(handles[4]), 10)}
	arguments = append(append(append(arguments, origins...), "--", spec.BinaryPath), spec.Arguments...)
	for i, argument := range arguments {
		arguments[i] = syscall.EscapeArg(argument)
	}
	commandLine, err := syscall.UTF16FromString(strings.Join(arguments, " "))
	if err != nil {
		return nil, err
	}
	directory, err := syscall.UTF16PtrFromString(spec.WorkingDirectory)
	if err != nil {
		return nil, err
	}
	application, err := syscall.UTF16PtrFromString(bridge)
	if err != nil {
		return nil, err
	}
	block := environmentBlock(spec)

	info := startupInfoEx{attributes: attributes}
	info.Cb = uint32(unsafe.Sizeof(info))
	info.Flags = syscall.STARTF_USESTDHANDLES
	info.StdInput, info.StdOutput, info.StdErr = handles[0], handles[1], handles[2]
	var process syscall.ProcessInformation
	ok, _, callErr := createProcess.Call(uintptr(unsafe.Pointer(application)), uintptr(unsafe.Pointer(&commandLine[0])),
		0, 0, 1, extendedStartupInfo|unicodeEnvironment|createNoWindow,
		uintptr(unsafe.Pointer(&block[0])), uintptr(unsafe.Pointer(directory)),
		uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&process)))
	if ok == 0 {
		return nil, fmt.Errorf("start the sandboxed process: %w", callErr)
	}
	_ = syscall.CloseHandle(process.Thread)

	sandboxed := &windowsProcess{stdin: ours[0], stdout: ours[1], process: process.Process, job: syscall.Handle(job)}
	go func() { _, _ = io.Copy(stderr, ours[2]); _ = ours[2].Close() }()
	go func() {
		_ = ServeHost(ours[3], ours[4], targets)
		_ = ours[3].Close()
		_ = ours[4].Close()
	}()
	return sandboxed, nil
}

// environmentBlock is exactly the specification plus what Windows needs to
// start a process. Nothing is inherited from this process but SystemRoot.
func environmentBlock(spec nodecode.LaunchSpec) []uint16 {
	root := os.Getenv("SystemRoot")
	values := map[string]string{
		"SystemRoot":   root,
		"PATH":         spec.DistributionRoot + ";" + root + `\System32`,
		"USERPROFILE":  spec.PrivateHome,
		"APPDATA":      spec.PrivateHome,
		"LOCALAPPDATA": spec.PrivateHome,
	}
	for name, value := range spec.Environment {
		values[name] = value
	}
	entries := make([]string, 0, len(values))
	for name, value := range values {
		entries = append(entries, name+"="+value)
	}
	slices.SortFunc(entries, func(a, b string) int { return strings.Compare(strings.ToUpper(a), strings.ToUpper(b)) })
	return utf16.Encode([]rune(strings.Join(entries, "\x00") + "\x00\x00"))
}

type windowsProcess struct {
	stdin, stdout *os.File
	mu            sync.Mutex
	waitMu        sync.Mutex
	process, job  syscall.Handle
	cleanup       func() error
}

func (p *windowsProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *windowsProcess) Stdout() io.ReadCloser { return p.stdout }

// Wait ends with the first process and takes the rest of the tree with it.
func (p *windowsProcess) Wait() error {
	p.waitMu.Lock()
	defer p.waitMu.Unlock()
	p.mu.Lock()
	process := p.process
	p.mu.Unlock()
	if process == 0 {
		return nil
	}
	if _, err := syscall.WaitForSingleObject(process, syscall.INFINITE); err != nil {
		return err
	}
	var code uint32
	err := syscall.GetExitCodeProcess(process, &code)
	p.mu.Lock()
	var cleanup func() error
	if p.process != 0 {
		_ = syscall.CloseHandle(p.job) // kill on close; all descendants are now gone.
		_ = syscall.CloseHandle(p.process)
		p.process, p.job = 0, 0
		cleanup, p.cleanup = p.cleanup, nil
	}
	p.mu.Unlock()
	if cleanup != nil {
		err = errors.Join(err, cleanup())
	}
	if err == nil && code != 0 {
		err = fmt.Errorf("exit status %d", code)
	}
	return err
}

// Kill ends every process in the sandbox.
func (p *windowsProcess) Kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == 0 {
		return nil
	}
	if ok, _, err := terminateJobObject.Call(uintptr(p.job), 1); ok == 0 {
		return err
	}
	return nil
}
