package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type CompatPair struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Upgrade  string `json:"upgrade"`
	Rollback string `json:"rollback"`
	Note     string `json:"note,omitempty"`
}

type Compat struct {
	Schema                 int          `json:"schema"`
	Release                string       `json:"release"`
	NodeStorageSchema      int          `json:"node_storage_schema"`
	AcceptedPairs          []CompatPair `json:"accepted_pairs"`
	RollbackRequiresBackup bool         `json:"rollback_requires_backup"`
}

func LoadCompat(path string) (*Compat, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("compat file must be a regular file")
	}
	if info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("compat file size is out of range")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Compat
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse compat matrix: %w", err)
	}
	if c.Schema != 1 {
		return nil, fmt.Errorf("unsupported compat schema %d", c.Schema)
	}
	return &c, nil
}

func (c *Compat) AcceptsUpgrade(from, to string) bool {
	for _, p := range c.AcceptedPairs {
		if p.From == from && p.To == to && (p.Upgrade == "verified" || p.Upgrade == "verified-synthetic") {
			return true
		}
	}
	return false
}
