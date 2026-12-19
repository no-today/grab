// httpx 模块的 Cookie 装载器。
// 解析 Netscape 格式文件（浏览器扩展与 yt-dlp 通用），与外部传入的 Cookie 一起经 fill 灌入 Client 的 Cookie 罐。
package httpx

import (
	"bufio"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const httpOnlyPrefix = "#HttpOnly_"

func loadNetscape(jar *cookiejar.Jar, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var cks []*http.Cookie
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		httpOnly := strings.HasPrefix(line, httpOnlyPrefix)
		line = strings.TrimPrefix(line, httpOnlyPrefix)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		if len(p) < 7 {
			continue
		}
		domain := p[0]
		ck := &http.Cookie{
			Name:     p[5],
			Value:    p[6],
			Path:     p[2],
			Secure:   p[3] == "TRUE",
			HttpOnly: httpOnly,
		}
		if exp, _ := strconv.ParseInt(p[4], 10, 64); exp > 0 {
			ck.Expires = time.Unix(exp, 0)
		}
		ck.Domain = domain
		cks = append(cks, ck)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	fill(jar, cks)
	return nil
}

// fill 把 Cookie 灌入罐。Domain 为浏览器原值：以点开头为域 Cookie，否则为仅限该主机的 Cookie。
func fill(jar *cookiejar.Jar, cks []*http.Cookie) {
	byHost := map[string][]*http.Cookie{}
	for _, c := range cks {
		ck := *c
		host := strings.TrimPrefix(ck.Domain, ".")
		if !strings.HasPrefix(ck.Domain, ".") {
			ck.Domain = ""
		}
		byHost[host] = append(byHost[host], &ck)
	}
	for host, group := range byHost {
		jar.SetCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, group)
	}
}
