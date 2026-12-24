package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"idios/internal/config"
	"idios/internal/domain"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxShelfPDFBytes int64 = 256 << 20

// shelfImportedBooksRoot is intentionally separate from a connected user library.
// Imported PDFs are owned by IDIOS and therefore survive disconnecting or rescanning
// any external folder. The database override keeps tests and portable installations isolated.
func shelfImportedBooksRoot() (string, error) {
	root := filepath.Join(filepath.Dir(config.DefaultDBPath()), "shelf-imports")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("%w: IDIOS could not prepare private PDF storage", domain.ErrUnavailable)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return "", fmt.Errorf("%w: IDIOS PDF storage permissions could not be secured", domain.ErrUnavailable)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("%w: IDIOS PDF storage is unavailable", domain.ErrUnavailable)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: IDIOS PDF storage is unavailable", domain.ErrUnavailable)
	}
	return resolved, nil
}

// ImportShelfPDF copies and validates one PDF into IDIOS-owned storage, then indexes it.
// A content hash makes repeat imports idempotent and keeps user-connected libraries untouched.
func (s *ShelfService) ImportShelfPDF(ctx context.Context, filename string, source io.Reader) (domain.ShelfBook, error) {
	if source == nil {
		return domain.ShelfBook{}, fmt.Errorf("%w: a PDF file is required", domain.ErrInvalid)
	}
	filename = strings.ReplaceAll(strings.TrimSpace(filename), string(rune(92)), "/")
	filename = filepath.Base(filename)
	if filename == "." || filename == "" || !strings.EqualFold(filepath.Ext(filename), ".pdf") {
		return domain.ShelfBook{}, fmt.Errorf("%w: choose a file with a .pdf extension", domain.ErrInvalid)
	}
	if err := invalidInputText("PDF filename", filename, 255, true); err != nil {
		return domain.ShelfBook{}, err
	}
	if len([]byte(filename)) > 255 {
		return domain.ShelfBook{}, fmt.Errorf("%w: PDF filename is too long for local storage", domain.ErrInvalid)
	}
	for _, r := range filename {
		if r < 0x20 || r == 0x7f {
			return domain.ShelfBook{}, fmt.Errorf("%w: PDF filename contains unsupported characters", domain.ErrInvalid)
		}
	}

	root, err := shelfImportedBooksRoot()
	if err != nil {
		return domain.ShelfBook{}, err
	}
	tmp, err := os.CreateTemp(root, ".shelf-import-*.tmp")
	if err != nil {
		return domain.ShelfBook{}, fmt.Errorf("%w: IDIOS could not create a temporary PDF file", domain.ErrUnavailable)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	digest := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmp, digest), io.LimitReader(source, maxShelfPDFBytes+1))
	if copyErr != nil {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: PDF upload could not be read", domain.ErrInvalid)
	}
	if written == 0 {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: the selected PDF is empty", domain.ErrInvalid)
	}
	if written > maxShelfPDFBytes {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: PDFs must be 256 MB or smaller", domain.ErrInvalid)
	}
	var prefix [1024]byte
	read, readErr := tmp.ReadAt(prefix[:], 0)
	if readErr != nil && readErr != io.EOF {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: PDF header could not be read", domain.ErrInvalid)
	}
	if !strings.Contains(string(prefix[:read]), "%PDF-") {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: the selected file does not contain a valid PDF header", domain.ErrInvalid)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return domain.ShelfBook{}, fmt.Errorf("%w: PDF could not be saved", domain.ErrUnavailable)
	}
	if err := tmp.Close(); err != nil {
		return domain.ShelfBook{}, fmt.Errorf("%w: PDF could not be saved", domain.ErrUnavailable)
	}

	id := "import-" + hex.EncodeToString(digest.Sum(nil))
	if existing, lookupErr := s.store.GetShelfBook(ctx, id); lookupErr == nil {
		if existing.Managed && existing.Available {
			return existing, nil
		}
		return domain.ShelfBook{}, fmt.Errorf("%w: an item with this PDF content already exists", domain.ErrConflict)
	} else if !errors.Is(lookupErr, domain.ErrNotFound) {
		return domain.ShelfBook{}, lookupErr
	}

	bookDir := filepath.Join(root, id)
	if err := os.Mkdir(bookDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return domain.ShelfBook{}, fmt.Errorf("%w: IDIOS could not prepare the imported book", domain.ErrUnavailable)
	}
	dirInfo, err := os.Lstat(bookDir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return domain.ShelfBook{}, fmt.Errorf("%w: imported book storage is not a safe directory", domain.ErrInvalid)
	}
	destination := filepath.Join(bookDir, filename)
	if _, err := os.Lstat(destination); err == nil {
		return domain.ShelfBook{}, fmt.Errorf("%w: imported PDF storage already exists", domain.ErrConflict)
	} else if !errors.Is(err, os.ErrNotExist) {
		return domain.ShelfBook{}, fmt.Errorf("%w: imported PDF storage is unavailable", domain.ErrUnavailable)
	}
	if err := os.Rename(tmpPath, destination); err != nil {
		return domain.ShelfBook{}, fmt.Errorf("%w: IDIOS could not save the imported PDF", domain.ErrUnavailable)
	}

	title := prettifyShelfTitle(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if title == "" {
		title = "Imported PDF"
	}
	book := domain.ShelfBook{
		ID: id, Title: title, DirectoryName: id, PDFFile: filename,
		Available: true, Managed: true, ReadingStatus: "unread", Tags: []string{},
	}
	created, err := s.store.CreateImportedShelfBook(ctx, book)
	if err != nil {
		_ = os.Remove(destination)
		_ = os.Remove(bookDir)
		if existing, lookupErr := s.store.GetShelfBook(ctx, id); lookupErr == nil && existing.Managed && existing.Available {
			return existing, nil
		}
		return domain.ShelfBook{}, err
	}
	return created, nil
}

// SaveShelfBookReadme creates or updates the optional Markdown README for an imported book.
// External connected folders remain read-only and are never modified by this endpoint.
func (s *ShelfService) SaveShelfBookReadme(ctx context.Context, id, content string) (string, error) {
	if len(content) > maxShelfReadmeBytes {
		return "", fmt.Errorf("%w: README must be 4 MB or smaller", domain.ErrInvalid)
	}
	if !utf8.ValidString(content) {
		return "", fmt.Errorf("%w: README must be valid UTF-8 text", domain.ErrInvalid)
	}
	book, err := s.GetShelfBook(ctx, id)
	if err != nil {
		return "", err
	}
	if !book.Managed {
		return "", fmt.Errorf("%w: README editing is available for PDFs imported into IDIOS", domain.ErrPermission)
	}
	root, err := shelfImportedBooksRoot()
	if err != nil {
		return "", err
	}
	if filepath.Base(book.DirectoryName) != book.DirectoryName || book.DirectoryName == "." || book.DirectoryName == "" {
		return "", fmt.Errorf("%w: invalid imported book directory", domain.ErrInvalid)
	}
	bookDir, err := filepath.EvalSymlinks(filepath.Join(root, book.DirectoryName))
	if err != nil {
		return "", fmt.Errorf("%w: imported book storage is unavailable", domain.ErrNotFound)
	}
	rel, err := filepath.Rel(root, bookDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: imported book resolves outside IDIOS storage", domain.ErrInvalid)
	}
	readmePath := filepath.Join(bookDir, "README.md")
	if info, statErr := os.Lstat(readmePath); statErr == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%w: README target is not a regular file", domain.ErrInvalid)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", fmt.Errorf("%w: README target is unavailable", domain.ErrUnavailable)
	}
	if err := os.WriteFile(readmePath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("%w: README could not be saved", domain.ErrUnavailable)
	}
	if err := s.store.SetShelfBookReadme(ctx, id, "README.md"); err != nil {
		return "", err
	}
	return content, nil
}
