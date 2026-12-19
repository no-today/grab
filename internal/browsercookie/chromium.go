// browsercookie 模块的 Chromium 读取器。
// 定位配置 → 复制 Cookies 库避开浏览器锁 → sqlite3 导出 JSON → 用钥匙串密钥解密 v10 值。
package browsercookie

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Chromium 在 macOS 上的固定加密参数。
const (
	keySalt       = "saltysalt"
	keyIterations = 1003
	keyLen        = 16
	v10Prefix     = "v10"
	// hashedDomainVersion 起，明文前 32 字节为 host_key 的 SHA-256，需剥离。
	hashedDomainVersion = 24
)

var chromiumIV = bytes.Repeat([]byte{' '}, aes.BlockSize)

// epochGapMicros 是 1601-01-01（Chromium 时间零点）到 Unix 零点的微秒数。
const epochGapMicros = 11_644_473_600 * 1_000_000

type row struct {
	Host      string `json:"host_key"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Secure    int    `json:"is_secure"`
	HTTPOnly  int    `json:"is_httponly"`
	Expires   int64  `json:"expires_utc"`
	Value     string `json:"value"`
	Encrypted string `json:"enc"` // hex
}

func readChromium(ctx context.Context, b browser, root, profile string) ([]*http.Cookie, error) {
	if profile == "" {
		profile = lastProfile(root)
	}
	db := filepath.Join(root, profile, "Cookies")
	if _, err := os.Stat(db); err != nil {
		return nil, fmt.Errorf("%s has no profile %q (pass %s:<profile>, as %s:Default)", b.name, profile, b.name, b.name)
	}
	tmp, err := os.MkdirTemp("", "grab-cookies-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	copyDB := filepath.Join(tmp, "Cookies")
	if err := copyFile(db, copyDB); err != nil {
		return nil, err
	}
	copyFile(db+"-wal", copyDB+"-wal") // 无 WAL 时忽略

	meta, err := sqlite(ctx, copyDB, "SELECT value FROM meta WHERE key='version'")
	if err != nil {
		return nil, err
	}
	var versions []struct {
		Value string `json:"value"`
	}
	json.Unmarshal(meta, &versions)
	version := 0
	if len(versions) > 0 {
		version, _ = strconv.Atoi(versions[0].Value)
	}
	raw, err := sqlite(ctx, copyDB, "SELECT host_key, name, path, is_secure, is_httponly, expires_utc, value, hex(encrypted_value) AS enc FROM cookies")
	if err != nil {
		return nil, err
	}
	var rows []row
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, fmt.Errorf("reading %s cookie database: %w", b.name, err)
		}
	}
	var key []byte
	out := make([]*http.Cookie, 0, len(rows))
	for _, r := range rows {
		value := r.Value
		if r.Encrypted != "" {
			if key == nil {
				if key, err = keychainKey(ctx, b.keychain); err != nil {
					return nil, err
				}
			}
			enc, _ := hex.DecodeString(r.Encrypted)
			if value, err = decrypt(key, enc, r.Host, version); err != nil {
				continue // 单条损坏不影响其余
			}
		}
		ck := &http.Cookie{
			Domain:   r.Host,
			Name:     r.Name,
			Value:    value,
			Path:     r.Path,
			Secure:   r.Secure == 1,
			HttpOnly: r.HTTPOnly == 1,
		}
		if r.Expires > 0 {
			ck.Expires = chromeTime(r.Expires)
		}
		out = append(out, ck)
	}
	return out, nil
}

// localState 是 Local State 中与配置相关的字段。
type localState struct {
	Profile struct {
		LastUsed  string `json:"last_used"`
		InfoCache map[string]struct {
			Name     string `json:"name"`
			UserName string `json:"user_name"`
		} `json:"info_cache"`
	} `json:"profile"`
}

func readLocalState(root string) (localState, error) {
	var st localState
	raw, err := os.ReadFile(filepath.Join(root, "Local State"))
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(raw, &st)
}

// lastProfile 从 Local State 取最近使用的配置目录名，取不到时用 Default。
func lastProfile(root string) string {
	if st, err := readLocalState(root); err == nil && st.Profile.LastUsed != "" {
		return st.Profile.LastUsed
	}
	return "Default"
}

// profiles 列出含 Cookies 库的配置目录及其显示名「名称 · 账号」，按目录名排序。
func profiles(root string) []Choice {
	st, _ := readLocalState(root)
	dirs, _ := filepath.Glob(filepath.Join(root, "*", "Cookies"))
	var out []Choice
	for _, db := range dirs {
		dir := filepath.Base(filepath.Dir(db))
		info := st.Profile.InfoCache[dir]
		label := strings.Join(nonEmpty(info.Name, info.UserName), " · ")
		out = append(out, Choice{Spec: dir, Label: label})
	}
	slices.SortFunc(out, func(a, b Choice) int { return strings.Compare(a.Spec, b.Spec) })
	return out
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func sqlite(ctx context.Context, db, query string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-readonly", "-json", db, query)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("sqlite3: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// keychainKey 取钥匙串中的浏览器密码并派生 AES 密钥。首次读取时 macOS 会弹窗请求授权。
func keychainKey(ctx context.Context, service string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-w", "-s", service).Output()
	if err != nil {
		return nil, fmt.Errorf("reading %q from the keychain was refused or failed: %w", service, err)
	}
	return pbkdf2.Key(sha1.New, strings.TrimSpace(string(out)), []byte(keySalt), keyIterations, keyLen)
}

// decrypt 解密 v10 值：AES-128-CBC、IV 为 16 个空格、PKCS#7 填充。
func decrypt(key, enc []byte, host string, version int) (string, error) {
	if !bytes.HasPrefix(enc, []byte(v10Prefix)) {
		return "", errors.New("unknown cookie encryption")
	}
	enc = enc[len(v10Prefix):]
	if len(enc) == 0 || len(enc)%aes.BlockSize != 0 {
		return "", errors.New("bad cookie length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	plain := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, chromiumIV).CryptBlocks(plain, enc)
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(plain) {
		return "", errors.New("bad cookie padding")
	}
	plain = plain[:len(plain)-pad]
	if version >= hashedDomainVersion && len(plain) >= 32 {
		plain = plain[32:]
	}
	return string(plain), nil
}

func chromeTime(us int64) time.Time { return time.UnixMicro(us - epochGapMicros) }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
