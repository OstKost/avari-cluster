package admin

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type storedUser struct {
	Password  string    `json:"password,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type stateData struct {
	Users map[string]storedUser `json:"users"`
}

type stateStore struct {
	mu   sync.Mutex
	path string
	data stateData
}

func loadState(path string) (*stateStore, error) {
	s := &stateStore{path: path, data: stateData{Users: map[string]storedUser{}}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, errors.New("admin state file unavailable")
	}
	var data stateData
	if json.Unmarshal(raw, &data) != nil {
		return nil, errors.New("admin state file invalid")
	}
	if data.Users == nil {
		data.Users = map[string]storedUser{}
	}
	s.data = data
	return s, nil
}

func userKey(node, name string) string {
	return node + "/" + name
}

func (s *stateStore) Get(node, name string) (storedUser, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.data.Users[userKey(node, name)]
	return u, ok
}

func (s *stateStore) Set(node, name string, u storedUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := userKey(node, name)
	previous, had := s.data.Users[key]
	s.data.Users[key] = u
	if err := s.saveLocked(); err != nil {
		if had {
			s.data.Users[key] = previous
		} else {
			delete(s.data.Users, key)
		}
		return err
	}
	return nil
}

func (s *stateStore) Delete(node, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := userKey(node, name)
	previous, had := s.data.Users[key]
	if !had {
		return nil
	}
	delete(s.data.Users, key)
	if err := s.saveLocked(); err != nil {
		s.data.Users[key] = previous
		return err
	}
	return nil
}

// migrateLegacyKeys moves pre-multi-node user entries under the entry node.
func (s *stateStore) migrateLegacyKeys(entryNode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for key, user := range s.data.Users {
		if !strings.Contains(key, "/") {
			delete(s.data.Users, key)
			s.data.Users[userKey(entryNode, key)] = user
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

func (s *stateStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("admin state directory unavailable")
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return errors.New("admin state write failed")
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return errors.New("admin state write failed")
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return errors.New("admin state write failed")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return errors.New("admin state write failed")
	}
	if err := tmp.Close(); err != nil {
		return errors.New("admin state write failed")
	}
	if err := os.Rename(name, s.path); err != nil {
		return errors.New("admin state write failed")
	}
	return nil
}
