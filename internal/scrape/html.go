// scrape 模块的轻量 HTML 读取层。
// 以正则读取 meta、标签与属性，不构建 DOM；通用嗅探与站点提取器共用。
package scrape

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	attrPair = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)
	titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// Meta 返回 property 或 name 为 key 的首个 meta content。key 不区分大小写。
func Meta(page, key string) string {
	for _, tag := range metaTag.FindAllString(page, -1) {
		a := Attrs(tag)
		if strings.EqualFold(a["property"], key) || strings.EqualFold(a["name"], key) {
			return a["content"]
		}
	}
	return ""
}

// Title 返回 og:title，缺失时回退到 <title>。
func Title(page string) string {
	if t := Meta(page, "og:title"); t != "" {
		return t
	}
	if m := titleTag.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// Tags 返回 page 中全部名为 names 之一的开始标签原文。
func Tags(page string, names ...string) []string {
	re := regexp.MustCompile(`(?is)<(?:` + strings.Join(names, "|") + `)\s[^>]*>`)
	return re.FindAllString(page, -1)
}

// Attrs 解析一个开始标签的属性；键统一小写，值已反转义。
func Attrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrPair.FindAllStringSubmatch(tag, -1) {
		v := m[3] + m[4] + m[5]
		out[strings.ToLower(m[1])] = html.UnescapeString(v)
	}
	return out
}

// Resolve 以 base 为基准解析相对地址；失败返回空串。
func Resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "blob:") {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.String()
}
