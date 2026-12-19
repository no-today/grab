// douyin 模块的 aweme 对象解析器。
// 分享页与页面上下文两条取数路径产出同一 aweme 结构，均经此转为 Media。
package douyin

import (
	"fmt"
	"strings"
	"time"

	"github.com/no-today/grab/internal/media"
	"github.com/no-today/grab/internal/scrape"
)

// playAPI 以 uri 取无水印视频；ratio 指定最高档位，line 指定 CDN 线路。
const playAPI = "https://www.iesdouyin.com/aweme/v1/play/?video_id=%s&ratio=1080p&line=0"

// playMaxSide 是 playAPI 的 ratio 对应的画面短边上限。
const playMaxSide = 1080

// playSize 把原片宽高换算成 playAPI 实际给出的宽高：短边超过上限时等比缩小。
// 详情接口偶尔不返回 bit_rate，只剩 play 一条流；按原片标 4K 会让画质档位失真。
func playSize(w, h int) (int, int) {
	short := min(w, h)
	if short <= playMaxSide {
		return w, h
	}
	return w * playMaxSide / short, h * playMaxSide / short
}

func fromAweme(a any) (*media.Media, error) {
	id := scrape.Str(a, "aweme_id")
	m := &media.Media{
		Site:      site,
		ID:        id,
		Title:     strings.TrimSpace(scrape.Str(a, "desc")),
		Author:    scrape.Str(a, "author", "nickname"),
		PageURL:   "https://www.douyin.com/video/" + id,
		Thumbnail: scrape.Str(a, "video", "cover", "url_list", 0),
		Published: scrape.Unix(a, "create_time"),
		Headers:   map[string]string{"Referer": "https://www.douyin.com/"},
	}
	// 图文帖的 video 是配乐，不是视频。
	if imgs := scrape.List(a, "images"); len(imgs) > 0 {
		m.PageURL = "https://www.douyin.com/note/" + id
		for _, img := range imgs {
			if u := scrape.Str(img, "url_list", -1); u != "" {
				m.Images = append(m.Images, media.Image{
					URL: u, Width: int(scrape.Int(img, "width")), Height: int(scrape.Int(img, "height")),
				})
			}
		}
		if len(m.Images) == 0 {
			return nil, media.Errorf(media.ErrChanged, site, "Douyin gave no picture of this post")
		}
		return m, nil
	}
	v := scrape.Get(a, "video")
	m.Duration = media.Seconds(time.Duration(scrape.Int(v, "duration")) * time.Millisecond)
	if uri := scrape.Str(v, "play_addr", "uri"); uri != "" && !strings.HasSuffix(uri, ".mp3") {
		w, h := playSize(int(scrape.Int(v, "width")), int(scrape.Int(v, "height")))
		m.Formats = append(m.Formats, media.Format{
			ID: "play", Kind: media.AV, Protocol: media.HTTPS, Ext: "mp4",
			URL:    fmt.Sprintf(playAPI, uri),
			Width:  w,
			Height: h,
			Note:   "no watermark",
		})
	}
	// 详情接口对同一档位常给出多条（不同 CDN 路径），按档位名保留第一条，使格式 ID 唯一。
	seen := map[string]bool{}
	for i, b := range scrape.List(v, "bit_rate") {
		addr := scrape.Get(b, "play_addr")
		u := scrape.Str(addr, "url_list", 0)
		if u == "" {
			continue
		}
		id := scrape.Str(b, "gear_name")
		if id == "" {
			id = fmt.Sprint("br", i)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		vcodec := "avc1"
		if scrape.Int(b, "is_h265") == 1 || scrape.Int(b, "is_bytevc1") == 1 {
			vcodec = "hvc1"
		}
		m.Formats = append(m.Formats, media.Format{
			ID: id, Kind: media.AV, Protocol: media.HTTPS, Ext: "mp4",
			URL:     strings.Replace(u, "playwm", "play", 1),
			VCodec:  vcodec,
			ACodec:  "mp4a",
			Width:   int(scrape.Int(addr, "width")),
			Height:  int(scrape.Int(addr, "height")),
			Bitrate: int(scrape.Int(b, "bit_rate")),
			Size:    scrape.Int(addr, "data_size"),
		})
	}
	m.PartialFormats = len(seen) == 0
	if len(m.Formats) == 0 {
		return nil, media.Errorf(media.ErrChanged, site, "Douyin gave no stream for this video")
	}
	return m, nil
}
