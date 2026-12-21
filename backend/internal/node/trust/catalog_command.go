package trust

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrCatalogRevoked = errors.New("catalog grant revoked")
var catalogIdentifier = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

type CatalogCommand struct {
	Operation, Owner, Action, User, Name string
	Epoch, Expected                      int64
}

func (c CatalogCommand) valid() bool {
	if !catalogIdentifier.MatchString(c.Operation) || !catalogIdentifier.MatchString(c.Owner) || c.Epoch < 1 {
		return false
	}
	if c.Action == "create" {
		if c.Expected != 0 || c.User != "" {
			return false
		}
	} else if c.Expected < 1 || c.Expected == 1<<63-1 || c.User == "" {
		return false
	}
	switch c.Action {
	case "delete":
		return c.Name == ""
	case "create", "rename":
		return utf8.ValidString(c.Name) && c.Name != "" && strings.TrimSpace(c.Name) == c.Name && !strings.ContainsRune(c.Name, 0)
	default:
		return false
	}
}

// VerifyCatalogCommand authenticates the signed fields and reads the exact
// grant in the caller's SQLite snapshot. Only an explicit revoke is terminal.
func VerifyCatalogCommand(ctx context.Context, tx *sql.Tx, cluster string, root ed25519.PublicKey, envelope []byte) (CatalogCommand, error) {
	const typ = "avari-catalog-command-v1"
	var pair []string
	if len(envelope) > 65536 || json.Unmarshal(envelope, &pair) != nil || len(pair) != 2 {
		return CatalogCommand{}, ErrUnauthorized
	}
	g, err := parseCatalogGrant(pair[0], root)
	if err != nil || g.cluster != cluster {
		return CatalogCommand{}, ErrUnauthorized
	}
	raw, err := verifyJWS(pair[1], typ, g.subject)
	if err != nil || !utf8.Valid(raw) {
		return CatalogCommand{}, ErrUnauthorized
	}
	fields, ok := array(raw, 10)
	if !ok {
		return CatalogCommand{}, ErrUnauthorized
	}
	var domain, lab, grant string
	var c CatalogCommand
	for i, dst := range []any{&domain, &lab, &grant, &c.Operation, &c.Owner, &c.Epoch, &c.Action, &c.User, &c.Expected, &c.Name} {
		if !decode(fields[i], dst) {
			return CatalogCommand{}, ErrUnauthorized
		}
	}
	if domain != typ || lab != cluster || grant != g.id || c.Owner != g.owner || c.Epoch != g.epoch || c.User != g.user || c.Action != g.action || !c.valid() {
		return CatalogCommand{}, ErrUnauthorized
	}
	var revoked bool
	err = tx.QueryRowContext(ctx, "SELECT revoked FROM grants WHERE grant_id=? AND grant_jws=?", g.id, pair[0]).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return CatalogCommand{}, ErrUnauthorized
	}
	if err != nil {
		return CatalogCommand{}, err
	}
	if revoked {
		return c, errors.Join(ErrUnauthorized, ErrCatalogRevoked)
	}
	now := time.Now().Unix()
	if now < g.start || now >= g.end {
		return CatalogCommand{}, ErrUnauthorized
	}
	return c, nil
}
