package action

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultTimeout = 2 * time.Minute
	maxTimeout     = 10 * time.Minute
	maxCommand     = 4000
	outputHead     = 2000
	outputTail     = 4800
)

// splitCommand parses one command line into argv. It never invokes a shell.
func splitCommand(line string) ([]string, error) {
	if len(line) > maxCommand {
		return nil, fmt.Errorf("command is longer than %d bytes", maxCommand)
	}
	if visible(line) != line {
		return nil, errors.New("command contains a line break or invisible character")
	}
	var args []string
	var word strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range line {
		if escaped {
			if r != '"' && r != '\'' && r != '\\' {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escaped = false
			continue
		}
		if quote != 0 && r == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t':
			if started {
				args = append(args, word.String())
				word.Reset()
				started = false
			}
		case strings.ContainsRune("|;&<>\x60$", r):
			return nil, fmt.Errorf("there is no shell: %q is not supported; run one program and quote literal characters", string(r))
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unterminated quote")
	}
	if started {
		args = append(args, word.String())
	}
	if len(args) == 0 || args[0] == "" {
		return nil, errors.New("give a command")
	}
	return args, nil
}

func resolve(directory, name string) (string, error) {
	if !strings.ContainsAny(name, "/\\") {
		return exec.LookPath(name)
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(directory, name)
	}
	return exec.LookPath(name)
}

func parseTimeout(value string) (time.Duration, error) {
	if value == "" {
		return defaultTimeout, nil
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 1 {
		return 0, errors.New("timeout is a number of seconds")
	}
	d := time.Duration(seconds) * time.Second
	if d > maxTimeout {
		d = maxTimeout
	}
	return d, nil
}

// environment passes only ordinary tool variables. IDIOS and shell secrets are excluded.
func environment() []string {
	names := []string{"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TERM", "TMPDIR"}
	if runtime.GOOS == "windows" {
		names = append(names, "SystemRoot", "SystemDrive", "TEMP", "TMP", "PATHEXT", "COMSPEC", "USERPROFILE", "APPDATA", "LOCALAPPDATA")
	}
	var env []string
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

type bounded struct {
	mu         sync.Mutex
	head, tail []byte
	dropped    int
}

func (b *bounded) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if room := outputHead - len(b.head); room > 0 {
		take := min(room, len(p))
		b.head = append(b.head, p[:take]...)
		p = p[take:]
	}
	b.tail = append(b.tail, p...)
	if over := len(b.tail) - outputTail; over > 0 {
		b.dropped += over
		b.tail = append(b.tail[:0], b.tail[over:]...)
	}
	return n, nil
}

func (b *bounded) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := string(b.head)
	if b.dropped > 0 {
		out += fmt.Sprintf("\n[%d bytes omitted]\n", b.dropped)
	}
	out += string(b.tail)
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, "?")
	}
	return out
}

func execute(ctx context.Context, directory, program string, argv []string, timeout time.Duration) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, argv[1:]...)
	cmd.Args[0] = argv[0]
	cmd.Dir, cmd.Env = directory, environment()
	output := &bounded{}
	cmd.Stdout, cmd.Stderr = output, output
	cmd.WaitDelay = 3 * time.Second
	isolate(cmd)
	err := cmd.Run()
	reap(cmd)
	if cmd.ProcessState == nil {
		return "", -1, fmt.Errorf("start command: %w", err)
	}
	code := cmd.ProcessState.ExitCode()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Sprintf("stopped after the %s timeout\n%s", timeout, output.String()), code, nil
	}
	if ctx.Err() != nil {
		return output.String(), code, ctx.Err()
	}
	return fmt.Sprintf("exit status %d\n%s", code, output.String()), code, nil
}
