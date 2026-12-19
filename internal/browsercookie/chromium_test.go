package browsercookie

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// encrypt 按 Chromium 规则加密，作为 decrypt 的对照实现。
func encrypt(t *testing.T, key []byte, plain string) []byte {
	b := []byte(plain)
	pad := aes.BlockSize - len(b)%aes.BlockSize
	for range pad {
		b = append(b, byte(pad))
	}
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(b))
	cipher.NewCBCEncrypter(block, chromiumIV).CryptBlocks(out, b)
	return append([]byte(v10Prefix), out...)
}

func TestDecrypt(t *testing.T) {
	key, _ := pbkdf2.Key(sha1.New, "peanuts", []byte(keySalt), keyIterations, keyLen)
	hash := sha256.Sum256([]byte(".youtube.com"))
	for _, c := range []struct {
		version int
		plain   string
	}{
		{23, "SAPISID-value"},
		{24, string(hash[:]) + "SAPISID-value"},
	} {
		got, err := decrypt(key, encrypt(t, key, c.plain), ".youtube.com", c.version)
		if err != nil || got != "SAPISID-value" {
			t.Errorf("version %d: got %q err %v", c.version, got, err)
		}
	}
	if _, err := decrypt(key, []byte("v11xxxx"), "", 24); err == nil {
		t.Error("v11 accepted")
	}
}

func TestChromeTime(t *testing.T) {
	// 2026-01-01T00:00:00Z
	got := chromeTime(13_411_699_200_000_000)
	if want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestProfiles(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"Profile 4", "Default", "System Profile"} {
		os.MkdirAll(filepath.Join(root, dir), 0o755)
	}
	os.WriteFile(filepath.Join(root, "Profile 4", "Cookies"), nil, 0o644)
	os.WriteFile(filepath.Join(root, "Default", "Cookies"), nil, 0o644)
	os.WriteFile(filepath.Join(root, "Local State"), []byte(`{"profile":{"last_used":"Profile 4",
		"info_cache":{"Profile 4":{"name":"Work","user_name":"a@b.c"},"Default":{"name":"Me"}}}}`), 0o644)
	got := profiles(root)
	want := []Choice{{"Default", "Me"}, {"Profile 4", "Work · a@b.c"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if lastProfile(root) != "Profile 4" {
		t.Error("last used")
	}
}
