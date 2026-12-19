// bilibili 模块的 playurl 解析器。
// 把 DASH 分离音视频（含杜比、Hi-Res）与旧式 durl 整段文件转为 media.Format。
package bilibili

import (
	"net/url"
	"strings"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

// 音频 ID 的可读名；30250 为杜比全景声，30251 为 Hi-Res 无损。
var audioNames = map[string]string{
	"30216": "64K", "30232": "132K", "30280": "192K", "30250": "Dolby Atmos", "30251": "Hi-Res",
}

func playFormats(play any) []media.Format {
	labels := map[string]string{}
	descs := scrape.List(play, "accept_description")
	for i, q := range scrape.List(play, "accept_quality") {
		labels[scrape.Str(q)] = scrape.Str(descs, i)
	}
	dash := scrape.Get(play, "dash")
	if dash == nil {
		return durlFormats(play, labels)
	}
	var out []media.Format
	for _, v := range scrape.List(dash, "video") {
		qn := scrape.Str(v, "id")
		codec := scrape.Str(v, "codecs")
		out = append(out, media.Format{
			ID:      qn + "-" + codecFamily(codec),
			Kind:    media.Video,
			URL:     streamURL(v),
			Ext:     "mp4",
			VCodec:  codec,
			Width:   int(scrape.Int(v, "width")),
			Height:  int(scrape.Int(v, "height")),
			FPS:     scrape.Float(v, "frameRate"),
			Bitrate: int(scrape.Int(v, "bandwidth")),
			Note:    labels[qn],
		})
	}
	audios := scrape.List(dash, "audio")
	audios = append(audios, scrape.List(dash, "dolby", "audio")...)
	if flac := scrape.Get(dash, "flac", "audio"); flac != nil {
		audios = append(audios, flac)
	}
	for _, a := range audios {
		id := scrape.Str(a, "id")
		out = append(out, media.Format{
			ID:      id,
			Kind:    media.Audio,
			URL:     streamURL(a),
			Ext:     "m4a",
			ACodec:  scrape.Str(a, "codecs"),
			Bitrate: int(scrape.Int(a, "bandwidth")),
			Note:    audioNames[id],
		})
	}
	for i := range out {
		out[i].Protocol = media.HTTPS
	}
	return out
}

// durlFormats 处理无 DASH 的旧稿件：仅在单段时可用，多段 FLV 拼接不在本工具职责内。
func durlFormats(play any, labels map[string]string) []media.Format {
	parts := scrape.List(play, "durl")
	if len(parts) != 1 {
		return nil
	}
	qn := scrape.Str(play, "quality")
	u := scrape.Str(parts[0], "url")
	ext := "flv"
	if strings.Contains(strings.SplitN(u, "?", 2)[0], ".mp4") {
		ext = "mp4"
	}
	return []media.Format{{
		ID:       qn,
		Kind:     media.AV,
		Protocol: media.HTTPS,
		URL:      u,
		Ext:      ext,
		Size:     scrape.Int(parts[0], "size"),
		Note:     labels[qn],
	}}
}

// streamURL 取流地址：主地址是 PCDN 节点（os=mcdn，或不在官方域名 bilivideo.com/.cn、akamaized.net 下）时改用备用地址里的官方镜像，
// PCDN 由第三方边缘设备承载，常中途断流。
func streamURL(v any) string {
	base := scrape.Str(v, "baseUrl")
	if base == "" {
		base = scrape.Str(v, "base_url")
	}
	if !isPCDN(base) {
		return base
	}
	backups := scrape.List(v, "backupUrl")
	if len(backups) == 0 {
		backups = scrape.List(v, "backup_url")
	}
	for _, b := range backups {
		if u, ok := b.(string); ok && !isPCDN(u) {
			return u
		}
	}
	return base
}

func isPCDN(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	if u.Query().Get("os") == "mcdn" {
		return true
	}
	for _, official := range []string{"bilivideo.com", "bilivideo.cn", "akamaized.net"} {
		if host == official || strings.HasSuffix(host, "."+official) {
			return false
		}
	}
	return true
}

func codecFamily(c string) string {
	switch {
	case strings.HasPrefix(c, "avc"):
		return "avc"
	case strings.HasPrefix(c, "hev"), strings.HasPrefix(c, "hvc"):
		return "hevc"
	case strings.HasPrefix(c, "av01"):
		return "av1"
	}
	family, _, _ := strings.Cut(c, ".")
	return family
}
