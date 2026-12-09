// Package leasetest is a fake of the part of Cloud Storage and the metadata server that the
// replica lease uses, for tests.
package leasetest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const token = "test-token"

// Storage keeps objects with generations, like Cloud Storage, and checks ifGenerationMatch.
type Storage struct {
	Server *httptest.Server

	mu         sync.Mutex
	objects    map[string][]byte
	generation map[string]int64
	next       int64
}

// New starts a fake that stops when the test ends.
func New(t *testing.T) *Storage {
	storage := &Storage{objects: map[string][]byte{}, generation: map[string]int64{}}
	storage.Server = httptest.NewServer(storage)
	t.Cleanup(storage.Server.Close)
	return storage
}

// StorageURL is for lease.Object.StorageURL.
func (s *Storage) StorageURL() string {
	return s.Server.URL
}

// TokenURL is for lease.Object.TokenURL.
func (s *Storage) TokenURL() string {
	return s.Server.URL + "/token"
}

// Object returns the stored content of the object called name, and whether it exists.
func (s *Storage) Object(name string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.objects[name]
	return body, ok
}

func (s *Storage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		serveToken(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+token {
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodGet {
		s.read(w, r)
		return
	}
	s.write(w, r)
}

func serveToken(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Metadata-Flavor") != "Google" {
		http.Error(w, "no Metadata-Flavor", http.StatusForbidden)
		return
	}
	_, _ = io.WriteString(w, `{"access_token":"`+token+`","expires_in":3600}`)
}

func (s *Storage) read(w http.ResponseWriter, r *http.Request) {
	_, name, found := strings.Cut(r.URL.Path, "/o/")
	if !found || r.URL.Query().Get("alt") != "media" {
		http.Error(w, "not a media download", http.StatusBadRequest)
		return
	}
	body, ok := s.objects[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Goog-Generation", strconv.FormatInt(s.generation[name], 10))
	_, _ = w.Write(body)
}

func (s *Storage) write(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	want, err := strconv.ParseInt(r.URL.Query().Get("ifGenerationMatch"), 10, 64)
	if err != nil {
		http.Error(w, "no ifGenerationMatch", http.StatusBadRequest)
		return
	}
	if s.generation[name] != want {
		http.Error(w, "precondition failed", http.StatusPreconditionFailed)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.next++
	s.objects[name] = body
	s.generation[name] = s.next
	_, _ = io.WriteString(w, `{"generation":"`+strconv.FormatInt(s.next, 10)+`"}`)
}
