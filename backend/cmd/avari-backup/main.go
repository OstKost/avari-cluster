// avari-backup creates encrypted offline copies or stages them for inspection.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
)

func main() {
	mode := flag.String("mode", "", "create, stage or compare-current")
	node := flag.String("node-dir", "/var/lib/avari-node", "private Node directory")
	state := flag.String("runtime-dir", "/var/lib/avari-runtime", "paused runtime directory")
	archive := flag.String("archive", "", "absolute encrypted file path")
	owner := flag.String("owner", "", "expected Owner ID")
	recipient := flag.String("recipient", "", "age X25519 public recipient (create)")
	identity := flag.String("identity", "", "private age X25519 identity file (stage)")
	digest := flag.String("sha256", "", "trusted encrypted file digest (stage)")
	dest := flag.String("dest", "", "new isolated directory (stage)")
	flag.Parse()
	if flag.NArg() != 0 || *owner == "" || (*mode != "compare-current" && !filepath.IsAbs(*archive)) {
		flag.Usage()
		os.Exit(2)
	}
	switch *mode {
	case "compare-current":
		if *identity == "" && *archive == "" && *digest == "" && *recipient == "" && filepath.IsAbs(*node) && filepath.IsAbs(*state) && filepath.IsAbs(*dest) && compareCurrent(*node, *state, *dest, *owner) == nil {
			fmt.Println("Exact offline match. Keep the source fenced and verify trust before handover.")
			return
		}
	case "create":
		r, e := age.ParseX25519Recipient(*recipient)
		if e == nil && *identity == "" && *dest == "" && *digest == "" && filepath.IsAbs(*node) && filepath.IsAbs(*state) {
			if sum, e := backup(*node, *state, *archive, *owner, r); e == nil {
				fmt.Println(sum)
				return
			}
		}
	case "stage":
		if filepath.IsAbs(*dest) && filepath.IsAbs(*identity) && *recipient == "" {
			key, e := readKey(*identity)
			if e == nil && restore(*archive, *dest, *owner, *digest, key) == nil {
				fmt.Println("Staged offline. Verify revocations and generations independently before recovery.")
				return
			}
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "offline backup failed: check paths, locks, identity and trusted digest")
	os.Exit(1)
}

func readKey(path string) (*age.X25519Identity, error) {
	f, e := regular(path)
	if e != nil {
		return nil, invalid
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return nil, invalid
	}
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return nil, invalid
	}
	var key *age.X25519Identity
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if key != nil {
			return nil, invalid
		}
		key, e = age.ParseX25519Identity(line)
		if e != nil {
			return nil, invalid
		}
	}
	if key == nil {
		return nil, invalid
	}
	return key, nil
}
