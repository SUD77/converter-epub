package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	maxUploadSize = 50 << 20 // 50 MB
	serverPort    = ":8080"
	jobTTL        = 10 * time.Minute
)

// job holds the temp file paths for a completed conversion, keyed by a
// one-time download token.
type job struct {
	epubPath string
	pdfPath  string
	pdfName  string
	created  time.Time
}

var (
	jobs            = make(map[string]*job)
	jobsMu          sync.Mutex
	ebookConvertBin string // resolved once at startup
)

// findEbookConvert locates the ebook-convert binary. It first checks PATH,
// then falls back to the default Calibre installation directory on Windows.
func findEbookConvert() (string, error) {
	if p, err := exec.LookPath("ebook-convert"); err == nil {
		return p, nil
	}
	// Common Windows installation path when PATH hasn't been refreshed.
	fallback := `C:\Program Files\Calibre2\ebook-convert.exe`
	if _, err := os.Stat(fallback); err == nil {
		return fallback, nil
	}
	return "", fmt.Errorf("ebook-convert not found in PATH or at %s", fallback)
}

// unsafeChars matches anything that is not safe in a file path or shell arg.
var unsafeChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// sanitizeFilename strips directory components and replaces unsafe characters
// so the name is safe to use in os/exec arguments and as a download filename.
func sanitizeFilename(name string) string {
	name = filepath.Base(name)
	name = unsafeChars.ReplaceAllString(name, "_")
	if name == "" || name == "." {
		name = "upload"
	}
	return name
}

// generateToken returns a cryptographically random hex string.
func generateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// writeJSON writes a JSON-encoded value with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// serveIndex serves the single-page frontend.
func serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join("static", "index.html"))
}

// handleConvert accepts a multipart EPUB upload, converts it to PDF via
// Calibre's ebook-convert, and returns a one-time download token as JSON.
func handleConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Enforce the size limit before parsing the body.
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "File too large. Maximum size is 50 MB.",
		})
		return
	}

	file, header, err := r.FormFile("epub")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "No file provided.",
		})
		return
	}
	defer file.Close()

	// Validate that the uploaded file is an EPUB.
	if !strings.EqualFold(filepath.Ext(header.Filename), ".epub") {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid file type. Only .epub files are accepted.",
		})
		return
	}

	// Generate a unique token that doubles as both a job ID and a temp dir suffix.
	token, err := generateToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal error."})
		return
	}

	// Each job gets its own temp directory to avoid filename collisions.
	tmpDir, err := os.MkdirTemp("", "epub-convert-"+token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal error."})
		return
	}

	baseName := sanitizeFilename(strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename)))
	epubPath := filepath.Join(tmpDir, baseName+".epub")
	pdfPath := filepath.Join(tmpDir, baseName+".pdf")

	// Persist the uploaded file to disk.
	out, err := os.Create(epubPath)
	if err != nil {
		os.RemoveAll(tmpDir)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save uploaded file."})
		return
	}
	if _, err = io.Copy(out, file); err != nil {
		out.Close()
		os.RemoveAll(tmpDir)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to save uploaded file."})
		return
	}
	out.Close()

	// Run Calibre. Both paths are already sanitized so they are safe to pass
	// directly as arguments without shell interpolation.
	cmd := exec.Command(ebookConvertBin, epubPath, pdfPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		os.RemoveAll(tmpDir)
		log.Printf("ebook-convert failed: %v\noutput: %s", err, output)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Conversion failed. Ensure Calibre is installed and the EPUB is not corrupted.",
		})
		return
	}

	// Register the job so the download handler can locate the output file.
	jobsMu.Lock()
	jobs[token] = &job{
		epubPath: epubPath,
		pdfPath:  pdfPath,
		pdfName:  baseName + ".pdf",
		created:  time.Now(),
	}
	jobsMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// handleDownload streams the converted PDF to the client and then deletes all
// temporary files for that job. The token is one-time use.
func handleDownload(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/download/")
	if token == "" {
		http.NotFound(w, r)
		return
	}

	jobsMu.Lock()
	j, ok := jobs[token]
	if ok {
		delete(jobs, token) // consume the token immediately
	}
	jobsMu.Unlock()

	if !ok {
		http.Error(w, "Download link not found or already used.", http.StatusNotFound)
		return
	}

	// Clean up the entire temp directory once the response is finished.
	defer os.RemoveAll(filepath.Dir(j.pdfPath))

	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, j.pdfName))
	w.Header().Set("Content-Type", "application/pdf")
	http.ServeFile(w, r, j.pdfPath)
}

// cleanupStaleJobs removes any jobs whose temp files were never downloaded
// within jobTTL, preventing disk leaks if a user abandons the page.
func cleanupStaleJobs() {
	ticker := time.NewTicker(jobTTL / 2)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-jobTTL)
		jobsMu.Lock()
		for token, j := range jobs {
			if j.created.Before(cutoff) {
				os.RemoveAll(filepath.Dir(j.pdfPath))
				delete(jobs, token)
				log.Printf("cleaned up stale job %s", token)
			}
		}
		jobsMu.Unlock()
	}
}

func main() {
	// Fail fast if Calibre is not available so the user gets a clear message.
	var err error
	ebookConvertBin, err = findEbookConvert()
	if err != nil {
		log.Fatalf("Calibre not found: %v\nPlease install Calibre from https://calibre-ebook.com/", err)
	}
	log.Printf("Using ebook-convert: %s", ebookConvertBin)

	go cleanupStaleJobs()

	mux := http.NewServeMux()
	mux.HandleFunc("/", serveIndex)
	mux.HandleFunc("/convert", handleConvert)
	mux.HandleFunc("/download/", handleDownload)

	log.Printf("EPUB → PDF Converter running at http://localhost%s", serverPort)
	log.Fatal(http.ListenAndServe(serverPort, mux))
}
