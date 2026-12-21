// avari-auth is the dedicated Telegram Mini App fallback auth service. It is
// the only process that holds the Bot Token and issues short-lived signed
// confirmations to Nodes over the internal network.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/tma"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8090", "internal listen address")
	tokenFile := flag.String("bot-token-file", "", "path to a 0600 file with the Telegram Bot Token")
	keyFile := flag.String("signing-key", "", "Ed25519 PKCS#8 private key PEM used for confirmations")
	maxAge := flag.Duration("max-age", 5*time.Minute, "maximum initData age")
	ttl := flag.Duration("ttl", 2*time.Minute, "confirmation lifetime")
	hashPassword := flag.Bool("hash-password", false, "read a password from stdin and print its Argon2id hash")
	flag.Parse()
	if *hashPassword {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			log.Fatal(err)
		}
		encoded, err := session.HashPassword(strings.TrimRight(line, "\r\n"))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(encoded)
		return
	}
	if *tokenFile == "" || *keyFile == "" {
		log.Fatal("bot-token-file and signing-key are required")
	}
	token, err := readSecret(*tokenFile)
	if err != nil {
		log.Fatal(err)
	}
	key, err := readKey(*keyFile)
	if err != nil {
		log.Fatal(err)
	}
	handler, err := tma.FallbackHandler(strings.TrimSpace(string(token)), key, *maxAge, *ttl, time.Now)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	log.Printf("avari-auth listening on %s", *listen)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func readSecret(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("bot token must be a private regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || len(b) > 4096 {
		return nil, errors.New("invalid bot token file")
	}
	return b, nil
}

func readKey(path string) (ed25519.PrivateKey, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("signing key must be a private regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return nil, errors.New("expected one Ed25519 PKCS#8 private key")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("expected Ed25519 private key")
	}
	return priv, nil
}
