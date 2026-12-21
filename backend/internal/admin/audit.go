package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type auditEntry struct {
	Time   string `json:"time"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

type auditStore struct {
	mu   sync.Mutex
	path string
}

func newAuditStore(path string) *auditStore {
	return &auditStore{path: path}
}

func (a *auditStore) append(entry auditEntry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(raw, '\n'))
}

func (a *auditStore) list(limit int) ([]auditEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	raw, err := os.ReadFile(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return []auditEntry{}, nil
	}
	if err != nil {
		return nil, errors.New("operations unavailable")
	}
	if len(raw) > 4<<20 {
		raw = raw[len(raw)-(4<<20):]
		if i := strings.IndexByte(string(raw), '\n'); i >= 0 {
			raw = raw[i+1:]
		}
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	entries := make([]auditEntry, 0, limit)
	for i := len(lines) - 1; i >= 0 && len(entries) < limit; i-- {
		if lines[i] == "" {
			continue
		}
		var entry auditEntry
		if json.Unmarshal([]byte(lines[i]), &entry) != nil {
			continue
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Service) audit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions || r.Header.Get("Authorization") == "" {
			next.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		s.auditLog.append(auditEntry{
			Time:   s.now().UTC().Format(time.RFC3339),
			Method: r.Method,
			Path:   r.URL.Path,
			Status: status,
		})
	})
}

func (s *Service) listOperations(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = n
	}
	if r.URL.RawQuery != "" && r.URL.Query().Get("limit") == "" {
		writeError(w, http.StatusBadRequest, "invalid query")
		return
	}
	entries, err := s.auditLog.list(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "operations unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operations": entries})
}

func defaultAuditPath(stateFile string) string {
	return filepath.Join(filepath.Dir(stateFile), "operations.jsonl")
}
