package selfupdate

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func keyPair(t *testing.T) ([]byte, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), private
}

func TestVerify(t *testing.T) {
	public, private := keyPair(t)
	otherPublic, _ := keyPair(t)
	exe := []byte("launcher")
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, Message("1.0.4-6", exe)))

	if err := Verify(public, "1.0.4-6", exe, signature+"\n"); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	for name, err := range map[string]error{
		"changed file":   Verify(public, "1.0.4-6", []byte("launcheR"), signature),
		"other release":  Verify(public, "1.0.5-7", exe, signature),
		"other key":      Verify(otherPublic, "1.0.4-6", exe, signature),
		"no signature":   Verify(public, "1.0.4-6", exe, ""),
		"not base64":     Verify(public, "1.0.4-6", exe, "%%%"),
		"no public key":  Verify(nil, "1.0.4-6", exe, signature),
		"broken PEM key": Verify([]byte("-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"), "1.0.4-6", exe, signature),
	} {
		if err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestReplaceAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher.exe")
	os.WriteFile(path, []byte("old"), 0755)
	os.WriteFile(path+".old", []byte("older"), 0755)

	if err := Replace(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "new" || read(t, path+".old") != "old" {
		t.Fatal("files not swapped")
	}
	if _, err := os.Stat(path + ".new"); err == nil {
		t.Fatal("temporary file left behind")
	}

	if err := Rollback(path); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "old" {
		t.Fatal("previous launcher not restored")
	}
}

func TestRollbackWhenNewLauncherIsGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher.exe")
	os.WriteFile(path+".old", []byte("old"), 0755)
	if err := Rollback(path); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "old" {
		t.Fatal("previous launcher not restored")
	}
}

func TestReplaceKeepsLauncherOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher.exe")
	os.WriteFile(path, []byte("old"), 0755)
	// A folder that cannot be removed blocks moving the launcher aside.
	os.MkdirAll(filepath.Join(path+".old", "blocked"), 0755)

	if err := Replace(path, []byte("new")); err == nil {
		t.Fatal("replace succeeded although the launcher could not be moved aside")
	}
	if read(t, path) != "old" {
		t.Fatal("launcher changed")
	}
	if _, err := os.Stat(path + ".new"); err == nil {
		t.Fatal("temporary file left behind")
	}
}
