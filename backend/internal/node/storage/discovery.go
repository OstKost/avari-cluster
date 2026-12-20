package storage

import "encoding/binary"

// AcceptDirectory persists the high-water mark before HTTP publication.
// Fixed-width big-endian blobs preserve unsigned ordering across 2^63.
func (s *Store) AcceptDirectory(cluster string, version uint64, digest [32]byte) (bool, error) {
	var v [8]byte
	binary.BigEndian.PutUint64(v[:], version)
	result, err := s.db.Exec(`INSERT INTO discovery_head(cluster,version,digest) VALUES(?,?,?)
 ON CONFLICT(cluster) DO UPDATE SET version=excluded.version,digest=excluded.digest
 WHERE excluded.version>discovery_head.version OR
 (excluded.version=discovery_head.version AND excluded.digest=discovery_head.digest)`, cluster, v[:], digest[:])
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
