package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrWriteConfirmationRequired = errors.New("explicit confirmation is required to write workspace files")
	ErrWriteConflict              = errors.New("workspace file changed since it was reviewed")
	ErrWriteTooLarge               = errors.New("workspace file content exceeds the write limit")
)

type WriteResult struct {
	Path             string    `json:"path"`
	PreviousSHA256   string    `json:"previous_sha256,omitempty"`
	SHA256           string    `json:"sha256"`
	Created          bool      `json:"created"`
	Size             int64     `json:"size"`
	ModifiedAt       time.Time `json:"modified_at"`
}

// Write updates or creates one supported text file beneath the granted root.
// Existing files require the SHA-256 observed during review, so a stale editor
// cannot silently overwrite a newer version. The replacement is written to a
// sibling temporary file and renamed into place only after the destination is
// revalidated.
func (r *Root) Write(relative, content, expectedSHA256 string, confirmed bool) (WriteResult, error) {
	if !confirmed {
		return WriteResult{}, ErrWriteConfirmationRequired
	}
	if r == nil || r.root == nil {
		return WriteResult{}, ErrInvalidRoot
	}
	clean, err := cleanRelativePath(relative, false)
	if err != nil {
		return WriteResult{}, err
	}
	leaf := filepath.Base(clean)
	if !textFile(leaf) {
		return WriteResult{}, ErrNotText
	}
	if len(content) > MaxPreviewBytes {
		return WriteResult{}, ErrWriteTooLarge
	}
	if !utf8.ValidString(content) || strings.IndexByte(content, 0) >= 0 {
		return WriteResult{}, ErrNotText
	}

	expected := strings.TrimSpace(strings.ToLower(expectedSHA256))
	if expected != "" {
		decoded, decodeErr := hex.DecodeString(expected)
		if decodeErr != nil || len(decoded) != sha256.Size {
			return WriteResult{}, ErrWriteConflict
		}
	}

	parts := strings.Split(filepath.ToSlash(clean), "/")
	parentPath := strings.Join(parts[:len(parts)-1], "/")
	if parentPath == "" {
		parentPath = "."
	}
	parent, err := openDirectoryRoot(r.root, parentPath)
	if err != nil {
		return WriteResult{}, err
	}
	defer parent.Close()

	pathInfo, statErr := parent.Lstat(leaf)
	created := errors.Is(statErr, os.ErrNotExist)
	var previousHash string
	mode := os.FileMode(0o600)
	if statErr != nil && !created {
		return WriteResult{}, fmt.Errorf("inspect workspace file before write: %w", statErr)
	}
	if created {
		if expected != "" {
			return WriteResult{}, ErrWriteConflict
		}
	} else {
		if pathInfo.Mode()&os.ModeSymlink != 0 {
			return WriteResult{}, ErrPathRejected
		}
		if !pathInfo.Mode().IsRegular() {
			return WriteResult{}, ErrNotText
		}
		if pathInfo.Size() > MaxPreviewBytes {
			return WriteResult{}, ErrTooLarge
		}
		file, openErr := parent.root.Open(leaf)
		if openErr != nil {
			return WriteResult{}, fmt.Errorf("open workspace file before write: %w", openErr)
		}
		info, infoErr := file.Stat()
		if infoErr != nil {
			_ = file.Close()
			return WriteResult{}, fmt.Errorf("stat workspace file before write: %w", infoErr)
		}
		if !info.Mode().IsRegular() || !os.SameFile(pathInfo, info) {
			_ = file.Close()
			return WriteResult{}, ErrPathRejected
		}
		if info.Size() > MaxPreviewBytes {
			_ = file.Close()
			return WriteResult{}, ErrTooLarge
		}
		previous, readErr := io.ReadAll(io.LimitReader(file, MaxPreviewBytes+1))
		closeErr := file.Close()
		if readErr != nil {
			return WriteResult{}, fmt.Errorf("read workspace file before write: %w", readErr)
		}
		if closeErr != nil {
			return WriteResult{}, fmt.Errorf("close workspace file after review: %w", closeErr)
		}
		if len(previous) > MaxPreviewBytes || !utf8.Valid(previous) || strings.IndexByte(string(previous), 0) >= 0 {
			return WriteResult{}, ErrNotText
		}
		if expected == "" {
			return WriteResult{}, ErrWriteConflict
		}
		sum := sha256.Sum256(previous)
		previousHash = hex.EncodeToString(sum[:])
		if previousHash != expected {
			return WriteResult{}, ErrWriteConflict
		}
		mode = info.Mode().Perm()
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return WriteResult{}, fmt.Errorf("generate temporary workspace filename: %w", err)
	}
	temporary := ".idios-mimi-" + hex.EncodeToString(nonce[:]) + ".tmp"
	file, err := parent.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return WriteResult{}, fmt.Errorf("create temporary workspace file: %w", err)
	}
	temporaryExists := true
	defer func() {
		if temporaryExists {
			_ = parent.root.Remove(temporary)
		}
	}()

	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return WriteResult{}, fmt.Errorf("set workspace file permissions: %w", err)
	}
	written, writeErr := io.WriteString(file, content)
	if writeErr == nil && written != len(content) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return WriteResult{}, fmt.Errorf("write workspace file content: %w", writeErr)
	}
	if closeErr != nil {
		return WriteResult{}, fmt.Errorf("close temporary workspace file: %w", closeErr)
	}

	currentInfo, currentErr := parent.Lstat(leaf)
	if created {
		if currentErr == nil || !errors.Is(currentErr, os.ErrNotExist) {
			return WriteResult{}, ErrWriteConflict
		}
	} else {
		if currentErr != nil || currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(pathInfo, currentInfo) {
			return WriteResult{}, ErrWriteConflict
		}
	}
	if err := parent.root.Rename(temporary, leaf); err != nil {
		return WriteResult{}, fmt.Errorf("atomically replace workspace file: %w", err)
	}
	temporaryExists = false

	info, err := parent.root.Stat(leaf)
	if err != nil {
		return WriteResult{}, fmt.Errorf("stat written workspace file: %w", err)
	}
	sum := sha256.Sum256([]byte(content))
	return WriteResult{
		Path: filepath.ToSlash(clean), PreviousSHA256: previousHash,
		SHA256: hex.EncodeToString(sum[:]), Created: created,
		Size: int64(len(content)), ModifiedAt: info.ModTime().UTC(),
	}, nil
}
