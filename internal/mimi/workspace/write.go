package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ErrChanged means a file is no longer what the caller last saw.
var ErrChanged = errors.New("the file changed since it was last seen")

// Hash identifies file content for Replace and Remove.
func Hash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// writable opens the parent of a file that Mimi may change. It applies the same
// path rules as Read: nothing hidden, no credentials, no symlinks, editable text only.
func (r *Root) writable(relative string) (parent *os.Root, leaf, clean string, err error) {
	if r == nil || r.root == nil {
		return nil, "", "", ErrInvalidRoot
	}
	clean, err = cleanRelativePath(relative, false)
	if err != nil {
		return nil, "", "", err
	}
	if !textFile(filepath.Base(clean)) {
		return nil, "", "", ErrNotText
	}
	clean = filepath.ToSlash(clean)
	directory, leaf := ".", clean
	if i := strings.LastIndexByte(clean, '/'); i >= 0 {
		directory, leaf = clean[:i], clean[i+1:]
	}
	parent, err = openDirectoryRoot(r.root, directory)
	if err != nil {
		return nil, "", "", err
	}
	return parent, leaf, clean, nil
}

// Current returns the normalised path and content of a file that may be changed.
// exists is false for a new file in an existing directory.
func (r *Root) Current(relative string) (clean, content string, exists bool, err error) {
	parent, leaf, clean, err := r.writable(relative)
	if err != nil {
		return "", "", false, err
	}
	defer parent.Close()
	if _, err := parent.Lstat(leaf); errors.Is(err, fs.ErrNotExist) {
		return clean, "", false, nil
	}
	file, err := r.Read(clean)
	if err != nil {
		return "", "", false, err
	}
	return clean, file.Content, true, nil
}

func checkContent(content string) error {
	if len(content) > MaxPreviewBytes {
		return ErrTooLarge
	}
	if !utf8.ValidString(content) || strings.IndexByte(content, 0) >= 0 {
		return ErrNotText
	}
	return nil
}

// Replace writes content to a file that still has the expected hash. An empty
// expectation creates the file and fails if it exists. An existing file is
// replaced atomically and keeps its permissions.
func (r *Root) Replace(relative, expect, content string) error {
	if err := checkContent(content); err != nil {
		return err
	}
	parent, leaf, clean, err := r.writable(relative)
	if err != nil {
		return err
	}
	defer parent.Close()
	if expect == "" {
		err := writeNew(parent, leaf, content, 0o644)
		if errors.Is(err, fs.ErrExist) {
			return ErrChanged
		}
		return err
	}
	info, err := parent.Lstat(leaf)
	if err != nil {
		return ErrChanged
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	temporary := ".mimi-" + hex.EncodeToString(random[:]) + ".tmp"
	if err := writeNew(parent, temporary, content, info.Mode().Perm()); err != nil {
		return err
	}
	defer parent.Remove(temporary) // a no-op once renamed
	// Check as late as possible, so a concurrent edit is not overwritten.
	if err := r.expect(clean, expect); err != nil {
		return err
	}
	return parent.Rename(temporary, leaf)
}

// Remove deletes a file that still has the expected hash.
func (r *Root) Remove(relative, expect string) error {
	parent, leaf, clean, err := r.writable(relative)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := r.expect(clean, expect); err != nil {
		return err
	}
	return parent.Remove(leaf)
}

func (r *Root) expect(clean, expect string) error {
	file, err := r.Read(clean)
	if err != nil || Hash(file.Content) != expect {
		return ErrChanged
	}
	return nil
}

func writeNew(parent *os.Root, name, content string, mode os.FileMode) error {
	file, err := parent.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = file.WriteString(content)
	if err == nil {
		err = file.Chmod(mode) // the umask must not change an existing mode
		if errors.Is(err, errors.ErrUnsupported) {
			err = nil
		}
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = parent.Remove(name)
		return fmt.Errorf("write workspace file: %w", err)
	}
	return nil
}
