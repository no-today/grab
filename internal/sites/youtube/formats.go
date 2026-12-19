// youtube 模块的 streamingData 解析器。
// 把 Innertube 流描述转为 media.Format，并记录待求解的 sig/n 挑战。
package youtube

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

// stream 是尚未完成 URL 解密的 Format。
type stream struct {
	media.Format
	raw    *url.URL
	sig    string // 加密签名，空表示无需解密
	sigKey string // 签名写回的查询参数名
	n      string // n 挑战原值，空表示无需变换
}

// streamPool 合并各客户端的流，同一 itag 先到者胜。
// canSolve 为假（没有 JS 运行时）时略过待解密的流，不让它占住 itag，后面客户端的免解密流仍可用。
type streamPool struct {
	canSolve bool
	streams  []stream
	skipped  bool // 有流因无法解密被略过
	seen     map[string]bool
}

func (p *streamPool) add(s stream) {
	if !p.canSolve && (s.n != "" || s.sig != "") {
		p.skipped = true
		return
	}
	if p.seen[s.ID] {
		return
	}
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	p.seen[s.ID] = true
	p.streams = append(p.streams, s)
}

func parseStreams(sd any, c client) []stream {
	var out []stream
	for _, key := range []string{"formats", "adaptiveFormats"} {
		for _, f := range scrape.List(sd, key) {
			if s, ok := parseStream(f, c); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func parseStream(f any, c client) (stream, bool) {
	if scrape.Get(f, "drmFamilies") != nil {
		return stream{}, false
	}
	s := stream{sigKey: "signature"}
	raw := scrape.Str(f, "url")
	if raw == "" {
		cipher, err := url.ParseQuery(scrape.Str(f, "signatureCipher"))
		if err != nil || cipher.Get("url") == "" {
			return stream{}, false // SABR 专属流，没有可直接下载的地址
		}
		raw, s.sig = cipher.Get("url"), cipher.Get("s")
		if sp := cipher.Get("sp"); sp != "" {
			s.sigKey = sp
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return stream{}, false
	}
	s.raw = u
	s.n = u.Query().Get("n")

	mime, codecs := mimeParts(scrape.Str(f, "mimeType"))
	kind, vcodec, acodec := classify(mime, codecs)
	if kind == 0 {
		return stream{}, false
	}
	id := scrape.Str(f, "itag")
	note := scrape.Str(f, "qualityLabel")
	lang, isDefault := "", false
	if track := scrape.Get(f, "audioTrack"); track != nil {
		lang = strings.SplitN(scrape.Str(track, "id"), ".", 2)[0]
		id += "-" + lang
		note = scrape.Str(track, "displayName")
		isDefault = scrape.Get(track, "audioIsDefault") == true
	}
	if scrape.Get(f, "isDrc") == true {
		id += "-drc"
		note += " DRC"
	}
	size, _ := strconv.ParseInt(scrape.Str(f, "contentLength"), 10, 64)
	s.Format = media.Format{
		ID:       id,
		Kind:     kind,
		Protocol: media.HTTPS,
		Ext:      extOf(mime, kind),
		VCodec:   vcodec,
		ACodec:   acodec,
		Width:    int(scrape.Int(f, "width")),
		Height:   int(scrape.Int(f, "height")),
		FPS:      scrape.Float(f, "fps"),
		Bitrate:  int(scrape.Int(f, "bitrate")),
		Size:     size,
		Lang:     lang,
		Default:  isDefault,
		Note:     strings.TrimSpace(note + " " + c.key),
		Headers:  map[string]string{"User-Agent": c.ua},
	}
	return s, true
}

// applySolutions 写回解密结果并生成最终 URL。缺解的流被丢弃，避免下载时 403。
func applySolutions(streams []stream, n, sig map[string]string) []media.Format {
	out := make([]media.Format, 0, len(streams))
	for _, s := range streams {
		q := s.raw.Query()
		if s.sig != "" {
			v, ok := sig[s.sig]
			if !ok {
				continue
			}
			q.Set(s.sigKey, v)
		}
		if s.n != "" {
			if v, ok := n[s.n]; ok {
				q.Set("n", v)
			} else if n != nil {
				continue
			}
		}
		u := *s.raw
		u.RawQuery = q.Encode()
		s.URL = u.String()
		out = append(out, s.Format)
	}
	return out
}

// mimeParts 拆分 `video/mp4; codecs="avc1.640028, mp4a.40.2"`。
func mimeParts(mt string) (string, []string) {
	base, params, _ := strings.Cut(mt, ";")
	var codecs []string
	if _, v, ok := strings.Cut(params, "codecs="); ok {
		for c := range strings.SplitSeq(strings.Trim(strings.TrimSpace(v), `"`), ",") {
			codecs = append(codecs, strings.TrimSpace(c))
		}
	}
	return strings.TrimSpace(base), codecs
}

func classify(mime string, codecs []string) (kind media.Kind, vcodec, acodec string) {
	isAudio := strings.HasPrefix(mime, "audio/")
	switch {
	case len(codecs) >= 2:
		return media.AV, codecs[0], codecs[1]
	case len(codecs) == 1 && isAudio:
		return media.Audio, "", codecs[0]
	case len(codecs) == 1 && strings.HasPrefix(mime, "video/"):
		return media.Video, codecs[0], ""
	}
	return 0, "", ""
}

func extOf(mime string, kind media.Kind) string {
	sub := strings.TrimPrefix(strings.TrimPrefix(mime, "video/"), "audio/")
	if sub == "mp4" && kind == media.Audio {
		return "m4a"
	}
	return sub
}
