// tiktok 模块的 WAF 挑战求解器。
// 页面返回 "Please wait..." 时，求解 sha256 工作量证明并生成放行 Cookie。
package tiktok

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// maxProof 与页面 JS 的搜索上界一致。
const maxProof = 1_000_000

var (
	csRe  = regexp.MustCompile(`id="cs" class="([^"]*)"`)
	wciRe = regexp.MustCompile(`id="wci" class="([^"]*)"`)
)

// solveWAF 解析挑战页，返回 Cookie 名与值。
// 挑战形如 {"v":{"a":base64,"c":base64},...}：寻找十进制数 n 使 sha256(a‖n) == c，把 n 以 base64 写入字段 d。
func solveWAF(page string) (name, value string, err error) {
	cs, wci := csRe.FindStringSubmatch(page), wciRe.FindStringSubmatch(page)
	if cs == nil || wci == nil {
		return "", "", errors.New("no challenge on the page")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(cs[1], "="))
	if err != nil {
		return "", "", err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", "", err
	}
	v, _ := data["v"].(map[string]any)
	a, errA := b64(v["a"])
	c, errC := b64(v["c"])
	if errA != nil || errC != nil {
		return "", "", errors.New("the challenge lacks its fields")
	}
	n, ok := proof(a, c)
	if !ok {
		return "", "", errors.New("the challenge has no answer")
	}
	data["d"] = base64.StdEncoding.EncodeToString([]byte(n))
	out, err := json.Marshal(data)
	if err != nil {
		return "", "", err
	}
	return wci[1], base64.StdEncoding.EncodeToString(out), nil
}

func proof(prefix, want []byte) (string, bool) {
	buf := make([]byte, 0, len(prefix)+8)
	for i := 0; i <= maxProof; i++ {
		buf = strconv.AppendInt(append(buf[:0], prefix...), int64(i), 10)
		if sum := sha256.Sum256(buf); bytes.Equal(sum[:], want) {
			return strconv.Itoa(i), true
		}
	}
	return "", false
}

func b64(v any) ([]byte, error) {
	s, _ := v.(string)
	if s == "" {
		return nil, errors.New("empty")
	}
	return base64.StdEncoding.DecodeString(s)
}
