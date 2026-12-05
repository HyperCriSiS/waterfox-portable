// Package selfupdate verifies a downloaded launcher and swaps it in.
package selfupdate

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"os"
	"strings"
)

// Message is the signed text. It binds the launcher to its release tag, so a
// signed launcher of an older release cannot be offered as a newer one.
func Message(tag string, exe []byte) []byte {
	sum := sha256.Sum256(exe)
	return []byte(tag + " " + hex.EncodeToString(sum[:]))
}

// Verify checks the base64 Ed25519 signature of exe for the release tag.
func Verify(publicKeyPEM []byte, tag string, exe []byte, signature string) error {
	block, _ := pem.Decode(publicKeyPEM)
	if block == nil {
		return errors.New("no public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return errors.New("not an Ed25519 public key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, Message(tag, exe), sig) {
		return errors.New("signature does not match")
	}
	return nil
}

// Replace puts content in place of the executable at path and keeps the
// previous file as path.old. Windows allows renaming a running executable but
// not overwriting it. On failure the previous executable stays in place.
func Replace(path string, content []byte) error {
	if err := os.WriteFile(path+".new", content, 0755); err != nil {
		os.Remove(path + ".new")
		return err
	}
	os.Remove(path + ".old")
	if err := os.Rename(path, path+".old"); err != nil {
		os.Remove(path + ".new")
		return err
	}
	if err := os.Rename(path+".new", path); err != nil {
		os.Rename(path+".old", path)
		os.Remove(path + ".new")
		return err
	}
	return nil
}

// Rollback undoes Replace when the new executable cannot be started. The new
// executable may already be gone, for example removed by a virus scanner.
func Rollback(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(path+".old", path)
}
