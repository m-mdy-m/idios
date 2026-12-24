package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"idios/internal/application"
	"idios/internal/config"
	"idios/internal/domain"
	"idios/internal/storage/sqlite"
)

func TestShelfCanImportPDFAndAddREADMEWithoutConnectingAFolder(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shelf-import.sqlite3")
	t.Setenv("IDIOS_DB", dbPath)
	store, err := sqlite.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	app := application.New(store)
	server := New(app, Options{Config: config.AppConfig{Server: config.ServerConfig{Host: "127.0.0.1", Port: 43170}}})
	handler := server.routes()
	pdf := []byte("%PDF-1.7\nminimal test fixture\n")

	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "Direct-Import_Book.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(pdf); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/shelf/import", &upload)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/shelf/import status = %d: %s", response.Code, response.Body.String())
	}

	var book domain.ShelfBook
	if err := json.Unmarshal(response.Body.Bytes(), &book); err != nil {
		t.Fatal(err)
	}
	if !book.Managed || !book.Available || book.PDFFile != "Direct-Import_Book.pdf" || book.ReadmeFile != "" {
		t.Fatalf("unexpected imported book: %+v", book)
	}
	if book.Title != "Direct Import Book" {
		t.Fatalf("title = %q, want filename-derived title", book.Title)
	}

	// Importing the same bytes again must reuse the existing catalogue entry.
	var duplicateUpload bytes.Buffer
	duplicateWriter := multipart.NewWriter(&duplicateUpload)
	duplicatePart, err := duplicateWriter.CreateFormFile("file", "renamed-copy.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := duplicatePart.Write(pdf); err != nil {
		t.Fatal(err)
	}
	if err := duplicateWriter.Close(); err != nil {
		t.Fatal(err)
	}
	duplicateRequest := httptest.NewRequest(http.MethodPost, "/api/shelf/import", &duplicateUpload)
	duplicateRequest.Header.Set("Content-Type", duplicateWriter.FormDataContentType())
	duplicateResponse := httptest.NewRecorder()
	handler.ServeHTTP(duplicateResponse, duplicateRequest)
	var duplicate domain.ShelfBook
	if duplicateResponse.Code != http.StatusCreated || json.Unmarshal(duplicateResponse.Body.Bytes(), &duplicate) != nil || duplicate.ID != book.ID {
		t.Fatalf("duplicate import = status %d, body %s; want existing book %q", duplicateResponse.Code, duplicateResponse.Body.String(), book.ID)
	}

	pdfRequest := httptest.NewRequest(http.MethodGet, "/api/shelf/books/"+book.ID+"/pdf", nil)
	pdfResponse := httptest.NewRecorder()
	handler.ServeHTTP(pdfResponse, pdfRequest)
	if pdfResponse.Code != http.StatusOK || !bytes.Equal(pdfResponse.Body.Bytes(), pdf) {
		t.Fatalf("GET imported PDF = status %d, body %q", pdfResponse.Code, pdfResponse.Body.Bytes())
	}

	readmeBody := bytes.NewBufferString(`{"content":"# Direct Import Book\n\nREADME added later."}`)
	readmeRequest := httptest.NewRequest(http.MethodPut, "/api/shelf/books/"+book.ID+"/readme", readmeBody)
	readmeResponse := httptest.NewRecorder()
	handler.ServeHTTP(readmeResponse, readmeRequest)
	if readmeResponse.Code != http.StatusOK {
		t.Fatalf("PUT README status = %d: %s", readmeResponse.Code, readmeResponse.Body.String())
	}
	var saved struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(readmeResponse.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Content != "# Direct Import Book\n\nREADME added later." {
		t.Fatalf("saved README = %q", saved.Content)
	}
	updated, err := app.GetShelfBook(request.Context(), book.ID)
	if err != nil || updated.ReadmeFile != "README.md" {
		t.Fatalf("updated book = %+v, err=%v", updated, err)
	}

	// An empty connected source can be scanned later without marking imported books offline.
	externalRoot := t.TempDir()
	externalBook := filepath.Join(externalRoot, "External-Book")
	if err := os.MkdirAll(externalBook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(externalBook, "README.md"), []byte("# External Book"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := app.SetShelfRootPath(request.Context(), externalRoot); err != nil {
		t.Fatal(err)
	}
	books, err := app.ScanShelfBooks(request.Context())
	if err != nil {
		t.Fatal(err)
	}
	foundImported, foundExternal := false, false
	for _, item := range books {
		if item.ID == book.ID {
			foundImported = item.Available && item.Managed
		}
		if item.ID == "External-Book" {
			foundExternal = item.Available && !item.Managed
		}
	}
	if !foundImported || !foundExternal {
		t.Fatalf("scan lost one of the source types: imported=%v external=%v books=%+v", foundImported, foundExternal, books)
	}
	if _, err := app.SaveShelfBookReadme(request.Context(), "External-Book", "# do not overwrite"); err == nil {
		t.Fatal("expected README editor to refuse modifying an external connected folder")
	}
}

func TestShelfImportRejectsNonPDFContent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shelf-invalid-import.sqlite3")
	t.Setenv("IDIOS_DB", dbPath)
	store, err := sqlite.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := New(application.New(store), Options{})
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "not-a-pdf.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("this is not a PDF"))
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/shelf/import", &upload)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	server.routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid PDF status = %d, want 400: %s", response.Code, response.Body.String())
	}
}
