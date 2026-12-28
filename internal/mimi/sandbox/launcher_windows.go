package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"idios/internal/mimi/nodecode"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	userenv  = syscall.NewLazyDLL("userenv.dll")

	createAppContainerProfile = userenv.NewProc("CreateAppContainerProfile")
	deriveAppContainerSid     = userenv.NewProc("DeriveAppContainerSidFromAppContainerName")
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
func (l Launcher) Launch(ctx context.Context, spec nodecode.LaunchSpec) (nodecode.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if spec.NetworkPolicy != "loopback-brokers-only" || spec.RawWorkspaceMounted ||
		!spec.NoHostHome || !spec.NoHostCredentials || !spec.NoUnapprovedMounts || l.BridgePath == "" {
		return nil, errors.New("launch specification is not one this sandbox can enforce")
	}

	// Resolve and validate every path before changing host ACLs. The only
	// filesystem grants are the pinned distribution (read-only) and private
	// Nodecode home (read/write); the user workspace is broker-only.
	root, err := resolveWindowsDirectory(spec.DistributionRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve the distribution: %w", err)
	}
	home, err := resolveWindowsDirectory(spec.PrivateHome)
	if err != nil {
		return nil, fmt.Errorf("resolve the private Nodecode home: %w", err)
	}
	if sameWindowsPath(root, home) || insideWindowsPath(root, home) || insideWindowsPath(home, root) {
		return nil, errors.New("the private Nodecode home must be separate from the distribution")
	}
	bridge, err := resolveWindowsFile(l.BridgePath)
	if err != nil {
		return nil, fmt.Errorf("resolve the sandbox bridge: %w", err)
	}
	binary, err := resolveWindowsFile(spec.BinaryPath)
	if err != nil {
		return nil, fmt.Errorf("resolve the Nodecode executable: %w", err)
	}
	if !insideWindowsPath(root, bridge) || !insideWindowsPath(root, binary) {
		return nil, errors.New("the bridge and Nodecode executable must be inside the pinned distribution")
	}
	working, err := resolveWindowsDirectory(spec.WorkingDirectory)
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
	if resolved, resolveErr := filepath.EvalSymlinks(storePath); resolveErr == nil {
		storePath = resolved
	}
	if !insideWindowsPath(home, storePath) {
		return nil, errors.New("Nodecode store must be inside its private home")
	}

	if len(spec.Filesystem) != 2 {
		return nil, errors.New("sandbox requires exactly the distribution and private-home filesystem grants")
	}
	seenDistribution, seenHome := false, false
	filesystem := []nodecode.PathAccess{{Path: root, ReadOnly: true}, {Path: home, ReadWrite: true}}
	for _, access := range spec.Filesystem {
		path, err := resolveWindowsDirectory(access.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve sandbox filesystem grant: %w", err)
		}
		switch {
		case sameWindowsPath(path, root) && access.ReadOnly && !access.ReadWrite && !seenDistribution:
			seenDistribution = true
		case sameWindowsPath(path, home) && access.ReadWrite && !access.ReadOnly && !seenHome:
			seenHome = true
		default:
			return nil, fmt.Errorf("sandbox filesystem grant %q is outside the approved distribution/private-home policy", access.Path)
		}
	}
	if !seenDistribution || !seenHome {
		return nil, errors.New("sandbox filesystem grants are incomplete")
	}

	for name, value := range spec.Environment {
		if strings.TrimSpace(name) == "" || strings.Contains(name, "=") || strings.IndexByte(name, 0) >= 0 || strings.IndexByte(value, 0) >= 0 {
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

	systemRoot := os.Getenv("SystemRoot")
	if strings.TrimSpace(systemRoot) == "" {
		return nil, errors.New("SystemRoot is not available; refusing to alter sandbox ACLs")
	}
	icacls := filepath.Join(systemRoot, "System32", "icacls.exe")
	if _, err := resolveWindowsFile(icacls); err != nil {
		return nil, fmt.Errorf("resolve icacls: %w", err)
	}
	spec.DistributionRoot = root
	spec.PrivateHome = home
	spec.BinaryPath = binary
	spec.WorkingDirectory = working
	spec.StorePath = storePath
	spec.Filesystem = filesystem

	sid, err := containerSID(home)
	if err != nil {
		return nil, err
	}
	sidText, err := sid.String()
	if err != nil {
		return nil, err
	}
	granted := make([]string, 0, len(filesystem))
	for _, access := range filesystem {
		granted = append(granted, access.Path)
	}
	leaseKey := sandboxACLLeaseKey(sidText, granted)
	if err := acquireSandboxACLLease(ctx, systemRoot, sidText, granted); err != nil {
		return nil, err
	}
	stderr := l.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	process, err := start(sid, bridge, targets, origins, spec, stderr, leaseKey)
	if err != nil {
		_ = releaseSandboxACLLease(systemRoot, leaseKey)
		return nil, err
	}
	return process, nil
}

func resolveWindowsDirectory(path string) (string, error) {
	canonical, err := filepath.EvalSymlinks(path)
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

func resolveWindowsFile(path string) (string, error) {
	canonical, err := filepath.EvalSymlinks(path)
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

var (
	sandboxACLMu sync.Mutex
	sandboxACLRefs = map[string]int{}
	sandboxACLPaths = map[string][]string{}
)

func sandboxACLLeaseKey(sidText string, paths []string) string {
	normalized := make([]string, len(paths))
	for index, path := range paths {
		normalized[index] = strings.ToLower(filepath.Clean(path))
	}
	slices.Sort(normalized)
	return strings.ToLower(sidText) + "|" + strings.Join(normalized, "|")
}

// acquireSandboxACLLease adds a set of temporary ACLs once per active SID/path
// lease. Concurrent sessions sharing an AppContainer identity share the lease.
func acquireSandboxACLLease(ctx context.Context, systemRoot, sidText string, paths []string) error {
	sandboxACLMu.Lock()
	defer sandboxACLMu.Unlock()
	key := sandboxACLLeaseKey(sidText, paths)
	if sandboxACLRefs[key] > 0 {
		sandboxACLRefs[key]++
		return nil
	}
	icacls := filepath.Join(systemRoot, "System32", "icacls.exe")
	granted := make([]string, 0, len(paths))
	for index, path := range paths {
		rights := "(OI)(CI)(RX)"
		if index == 1 {
			rights = "(OI)(CI)(M)"
		}
		granted = append(granted, path)
		output, err := exec.CommandContext(ctx, icacls, path, "/grant", "*"+sidText+":"+rights, "/T", "/Q").CombinedOutput()
		if err != nil {
			_ = removeSandboxACLs(systemRoot, sidText, granted)
			return fmt.Errorf("grant sandbox access to %s: %w: %s", path, err, output)
		}
	}
	sandboxACLRefs[key] = 1
	sandboxACLPaths[key] = append([]string(nil), paths...)
	return nil
}

// releaseSandboxACLLease removes the temporary ACLs only after the final
// runtime using the same AppContainer SID and filesystem paths has exited.
func releaseSandboxACLLease(systemRoot, key string) error {
	if strings.TrimSpace(systemRoot) == "" {
		systemRoot = os.Getenv("SystemRoot")
	}
	sandboxACLMu.Lock()
	defer sandboxACLMu.Unlock()
	refs := sandboxACLRefs[key]
	if refs == 0 {
		return nil
	}
	if refs > 1 {
		sandboxACLRefs[key] = refs - 1
		return nil
	}
	paths := sandboxACLPaths[key]
	delete(sandboxACLRefs, key)
	delete(sandboxACLPaths, key)
	return removeSandboxACLs(systemRoot, strings.SplitN(key, "|", 2)[0], paths)
}

func removeSandboxACLs(systemRoot, sidText string, paths []string) error {
	if sidText == "" || len(paths) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	icacls := filepath.Join(systemRoot, "System32", "icacls.exe")
	var joined error
	for index := len(paths) - 1; index >= 0; index-- {
		if output, err := exec.CommandContext(ctx, icacls, paths[index], "/remove", "*"+sidText, "/T", "/Q").CombinedOutput(); err != nil {
			joined = errors.Join(joined, fmt.Errorf("remove sandbox ACL from %s: %w: %s", paths[index], err, output))
		}
	}
	return joined
}
// containerSID creates, or finds again, the identity that owns this private home.
func containerSID(home string) (*syscall.SID, error) {
	digest := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	name, err := syscall.UTF16PtrFromString(fmt.Sprintf("idios.mimi.%x", digest[:12]))
	if err != nil {
		return nil, err
	}
	var sid *syscall.SID
	result, _, _ := createAppContainerProfile.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(name)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if uint32(result) == 0x800700B7 { // the profile already exists
		result, _, _ = deriveAppContainerSid.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&sid)))
	}
	if uint32(result) != 0 {
		return nil, fmt.Errorf("create the AppContainer profile: HRESULT 0x%08x", uint32(result))
	}
	return sid, nil
}

func start(sid *syscall.SID, bridge string, targets, origins []string, spec nodecode.LaunchSpec, stderr io.Writer, leaseKey string) (_ nodecode.Process, err error) {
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

	sandboxed := &windowsProcess{stdin: ours[0], stdout: ours[1], process: process.Process, job: syscall.Handle(job), aclLeaseKey: leaseKey}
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
	process, job  syscall.Handle
	aclLeaseKey   string
}

func (p *windowsProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *windowsProcess) Stdout() io.ReadCloser { return p.stdout }

// Wait ends with the first process and takes the rest of the tree with it.
func (p *windowsProcess) Wait() error {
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
	processErr := syscall.GetExitCodeProcess(process, &code)
	p.mu.Lock()
	if p.process != 0 {
		_ = syscall.CloseHandle(p.job) // kill on close
		_ = syscall.CloseHandle(p.process)
		p.process, p.job = 0, 0
	}
	leaseKey := p.aclLeaseKey
	p.aclLeaseKey = ""
	p.mu.Unlock()

	if processErr == nil && code != 0 {
		processErr = fmt.Errorf("exit status %d", code)
	}
	aclErr := releaseSandboxACLLease("", leaseKey)
	return errors.Join(processErr, aclErr)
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
