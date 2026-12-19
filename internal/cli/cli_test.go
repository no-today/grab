package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/no-today/grab/internal/extractor"
	"github.com/no-today/grab/internal/media"
)

func TestQuickStart(t *testing.T) {
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	var out bytes.Buffer
	if code := Run(nil, nil, &out, io.Discard); code != 0 {
		t.Fatal(code)
	}
	for _, example := range []string{`grab "链接"`, `grab text "链接"`, `grab frame "链接"`, `grab info "链接"`} {
		if !strings.Contains(out.String(), example) {
			t.Errorf("missing %s in %s", example, out.String())
		}
	}
	if strings.Count(out.String(), "\n") > 7 {
		t.Errorf("quick start should fit in a few lines: %s", out.String())
	}
}

func TestHelpLanguage(t *testing.T) {
	for _, c := range []struct {
		all, messages, lang string
		zh                  bool
	}{
		{"zh_CN.UTF-8", "en_US", "en_US", true},
		{"C", "zh_CN", "zh_CN", false},
		{"", "zh-Hant-TW", "en_US", true},
		{"", "en_GB", "zh_CN", false},
		{"", "", "zh", true},
		{"", "", "ja_JP.UTF-8", false},
	} {
		t.Setenv("LC_ALL", c.all)
		t.Setenv("LC_MESSAGES", c.messages)
		t.Setenv("LANG", c.lang)
		for _, page := range []struct {
			args   []string
			zh, en string
		}{
			{nil, "下载视频", "Download a video"},
			{[]string{"--help"}, "只下载音频", "Download audio only"},
			{[]string{"text", "-h"}, "只要正文", "Omit the heading"},
			{[]string{"help", "frame"}, "按画面切换", "Take frames at scene changes"},
			{[]string{"info", "--help"}, "临时下载链接", "temporary download links"},
		} {
			var out bytes.Buffer
			code := Run(nil, page.args, &out, io.Discard)
			if code != 0 || strings.Contains(out.String(), page.zh) != c.zh || strings.Contains(out.String(), page.en) == c.zh {
				t.Errorf("locale %+v, grab %v, exit %d: %s", c, page.args, code, out.String())
			}
		}
	}
}

func TestDownloadIsRoot(t *testing.T) {
	for _, args := range [][]string{{"youtu.be/x"}, {"--audio", "youtu.be/x"}, {"youtu.be/x", "-o", "tmp"}, {"-"}} {
		root := newRoot(nil, io.Discard, io.Discard)
		cmd, rest, err := root.Find(args)
		if err != nil || cmd != root {
			t.Fatalf("%v: %v, %v", args, cmd, err)
		}
		if err := cmd.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		if err := cmd.ValidateArgs(cmd.Flags().Args()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommandSuggestions(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	for input, want := range map[string]string{
		"get": "choose text, frame or info",
		"-x":  "--audio", "inof": "Did you mean grab info", "texts": "Did you mean grab text", "txet": "Did you mean grab text",
	} {
		var stderr bytes.Buffer
		if code := Run(nil, []string{input, "example.com/clip"}, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), want) {
			t.Errorf("%s: exit %d, want %q in %q", input, code, want, stderr.String())
		}
	}
}

// complete 以 cobra 补全协议请求候选，返回候选值（去掉说明与末行指令）。
func complete(t *testing.T, args ...string) []string {
	t.Helper()
	var out bytes.Buffer
	Run(nil, append([]string{"__complete"}, args...), &out, io.Discard)
	var vals []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasPrefix(line, ":") || line == "" {
			continue
		}
		v, _, _ := strings.Cut(line, "\t")
		vals = append(vals, v)
	}
	return vals
}

func TestCompletion(t *testing.T) {
	t.Setenv(EnvConfig, "/nonexistent")
	commands := complete(t, "")
	for _, name := range []string{"text", "frame", "info"} {
		if !slices.Contains(commands, name) {
			t.Errorf("missing %s: %v", name, commands)
		}
	}
	for _, name := range []string{"completion"} {
		if slices.Contains(commands, name) {
			t.Errorf("unexpected %s: %v", name, commands)
		}
	}
	if got := complete(t, "youtu.be/x", "--emb"); !slices.Equal(got, []string{"--embed-subs"}) {
		t.Errorf("download flags: %v", got)
	}
	if got := complete(t, "youtu.be/x", "--subs", "zh,"); !slices.Contains(got, "zh,en") || slices.Contains(got, "zh,zh") || slices.Contains(got, "zh,all") {
		t.Errorf("subs: %v", got)
	}
	if got := complete(t, "youtu.be/x", "--quality", ""); len(got) == 0 || got[0] != "high" || !slices.Contains(got, "1080") {
		t.Errorf("quality: %v", got)
	}
	t.Setenv("https_proxy", "http://127.0.0.1:7897")
	if got := complete(t, "info", "u", "--proxy", ""); !slices.Contains(got, "http://127.0.0.1:7897") {
		t.Errorf("proxy: %v", got)
	}
}

func TestUsageExitCodes(t *testing.T) {
	withConfig(t, "")
	for _, args := range [][]string{
		{"info"}, {"text"}, {"frame"}, {"--audio"}, {"--max-hieght", "3", "youtu.be/x"},
		{"nosuch", "youtu.be/x"},
		{"--subs-only", "--subs", "", "youtu.be/x"},
	} {
		if code := Run(nil, args, io.Discard, io.Discard); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestSharedOptions(t *testing.T) {
	for _, name := range []string{"text", "frame"} {
		for _, flag := range []string{"--scenes", "--from", "--to"} {
			if got := complete(t, name, "u", flag); !slices.Contains(got, flag) {
				t.Errorf("%s %s: %v", name, flag, got)
			}
		}
	}
}

// 同一个视频通过详情、转文字和只下载字幕三条路径，验证输出和配置都按用户意图生效。
type subtitleSite struct{ url string }

func (subtitleSite) Name() string        { return "Test" }
func (subtitleSite) Match(*url.URL) bool { return true }
func (s subtitleSite) Extract(context.Context, *extractor.Env, *url.URL) (*media.Media, error) {
	return &media.Media{
		ID: "clip", Title: "示例",
		Formats: []media.Format{
			{Kind: media.Video, Height: 720},
			{Kind: media.Video, Width: 1920, Height: 1080},
			{Kind: media.AV, Width: 1080, Height: 1920, URL: s.url + "/clip.mp4"},
			{Kind: media.Audio, Ext: "m4a", URL: s.url + "/clip.m4a"},
		},
		Subtitles: []media.Subtitle{
			{URL: s.url + "/zh.vtt", Lang: "zh", Ext: "vtt"},
			{URL: s.url + "/en.vtt", Lang: "en", Ext: "vtt"},
		},
	}, nil
}

func TestVideoResults(t *testing.T) {
	const vtt = "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n第一句。\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, vtt)
	}))
	defer server.Close()
	dir := t.TempDir()
	t.Setenv("GRAB_CACHE", dir)
	withConfig(t, "output = "+dir+"\n")
	reg := extractor.NewRegistry(nil, subtitleSite{server.URL})
	run := func(args ...string) string {
		t.Helper()
		var out, log bytes.Buffer
		if code := Run(reg, args, &out, &log); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, log.String())
		}
		return strings.TrimSpace(out.String())
	}
	const link = "example.com/clip"
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	if got := run("info", link); !strings.Contains(got, "1080p、720p") || strings.Count(got, "1080p") != 1 {
		t.Errorf("info: %s", got)
	}
	t.Setenv("LC_ALL", "C")
	if got := run("info", link); !strings.Contains(got, "Quality") || !strings.Contains(got, "1080p, 720p") || strings.Contains(got, "标题") {
		t.Errorf("English info: %s", got)
	}
	if got := run("info", link, "--json"); strings.Contains(got, server.URL) || !strings.Contains(got, `"formats"`) {
		t.Errorf("info --json: %s", got)
	}
	if got := run("text", link, "--plain"); got != "第一句。" {
		t.Errorf("text: %s", got)
	}
	for _, c := range []struct{ lang, mode, warning string }{
		{"fr", "--plain", "no subtitles for fr; using zh"},
		{"fr", "--json", "no subtitles for fr; using zh"},
		{"fr,en", "--plain", ""},
	} {
		var out, log bytes.Buffer
		if code := Run(reg, []string{"text", link, "--lang", c.lang, c.mode}, &out, &log); code != 0 {
			t.Fatal(code, log.String())
		}
		if strings.Contains(log.String(), "warning:") != (c.warning != "") || !strings.Contains(log.String(), c.warning) {
			t.Errorf("language %s: %s", c.lang, log.String())
		}
		if c.mode == "--plain" && strings.TrimSpace(out.String()) != "第一句。" {
			t.Errorf("plain: %s", out.String())
		}
		if c.mode == "--json" && !strings.Contains(out.String(), c.warning) {
			t.Errorf("%s: %s", c.mode, out.String())
		}
	}
	// 文字稿的标签是给 agent 的约定，不随终端语言变；终端提示跟随语言。
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	var out, log bytes.Buffer
	if Run(reg, []string{"text", link, "--lang", "fr"}, &out, &log); !strings.Contains(out.String(), "\nwarning: no subtitles for fr") || !strings.Contains(log.String(), "没有 fr 字幕") {
		t.Errorf("Chinese terminal: %s / %s", out.String(), log.String())
	}
	path := run(link, "--subs-only", "--subs", "zh")
	if body, err := os.ReadFile(path); err != nil || string(body) != vtt {
		t.Errorf("subtitles: %q, %v", body, err)
	}
}

func TestDownloadSubtitleOverrides(t *testing.T) {
	for _, c := range []struct {
		name  string
		args  []string
		files []string
	}{
		{"disable configured embedding", []string{"--subs", ""}, []string{"/clip.mp4"}},
		{"audio ignores defaults", []string{"--audio"}, []string{"/clip.m4a"}},
		{"audio with sidecar", []string{"--audio", "--subs", "en"}, []string{"/clip.m4a", "/en.vtt"}},
		{"subtitles only", []string{"--subs-only"}, []string{"/zh.vtt"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var subtitles atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, ".vtt") {
					subtitles.Add(1)
				}
				http.ServeContent(w, r, r.URL.Path, time.Time{}, strings.NewReader(r.URL.Path))
			}))
			defer server.Close()
			withConfig(t, "output = "+t.TempDir()+"\nsubs = zh\nembed-subs = true\n")
			var out, log bytes.Buffer
			args := append([]string{"example.com/clip"}, c.args...)
			if code := Run(extractor.NewRegistry(nil, subtitleSite{server.URL}), args, &out, &log); code != 0 {
				t.Fatalf("exit %d: %s", code, log.String())
			}
			var got []string
			for path := range strings.Lines(out.String()) {
				body, err := os.ReadFile(strings.TrimSpace(path))
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, string(body))
			}
			wantSubs := slices.ContainsFunc(c.files, func(path string) bool { return strings.HasSuffix(path, ".vtt") })
			if !slices.Equal(got, c.files) || (subtitles.Load() > 0) != wantSubs {
				t.Errorf("files %v, subtitle requests %d, want %v", got, subtitles.Load(), c.files)
			}
		})
	}
}

func TestInvalidOptionsBeforeOpeningVideo(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	withConfig(t, "cookies = "+t.TempDir()+"/missing.txt\n")
	for _, args := range [][]string{
		{"frame", "--at", "abc"}, {"frame", "--at", "NaN"}, {"frame", "--around", "abc"}, {"frame", "--every", "0s"},
		{"frame", "--from", "abc"}, {"frame", "--to", "5", "--from", "10"},
		{"frame", "--at", "5", "--every", "2s"}, {"frame", "--scenes", "--every", "1s"},
		{"frame", "--at", "1", "--around", "2"}, {"frame", "--grid", "11x1"},
		{"frame", "--every", "1s", "--to", "30"}, {"frame", "--at", strings.Repeat("1,", 30) + "2"},
		{"frame", "--size", "10"}, {"frame", "--at", ""},
		{"text", "--srt", "--scenes"}, {"text", "--plain", "--scenes"}, {"text", "--srt", "--screen"}, {"text", "--srt", "--plain"},
	} {
		var log bytes.Buffer
		code := Run(nil, append(args, "example.com/clip"), io.Discard, &log)
		if code != 2 || !strings.Contains(log.String(), args[1]) || !strings.HasPrefix(log.String(), "usage error") || strings.Contains(log.String(), "missing.txt") {
			t.Errorf("%v: exit %d, %s", args, code, log.String())
		}
	}
}

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	if code := Run(nil, []string{"--version"}, &out, io.Discard); code != 0 || !strings.HasPrefix(out.String(), "grab ") {
		t.Errorf("code %d, output %q", code, out.String())
	}
}

// renewingSite 每次解析给出新的地址，模拟签名直链。
type renewingSite struct {
	url   string
	calls *atomic.Int32
}

func (renewingSite) Name() string        { return "Test" }
func (renewingSite) Match(*url.URL) bool { return true }
func (s renewingSite) Extract(context.Context, *extractor.Env, *url.URL) (*media.Media, error) {
	link := fmt.Sprintf("%s/%d", s.url, s.calls.Add(1))
	return &media.Media{ID: "clip", Title: "clip", Formats: []media.Format{{ID: "av", Kind: media.AV, Height: 720, URL: link}}}, nil
}

// 地址中途被 403 拒绝时换新地址，从断点继续；一直被拒则在两次更新后放弃。
func TestRenewRefusedLink(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 25<<20/16) // 三段
	for _, c := range []struct {
		name            string
		recovers        bool
		code, extracted int
	}{{"recovers", true, 0, 2}, {"gives up", false, 1, 3}} {
		t.Run(c.name, func(t *testing.T) {
			var calls, firstChunk atomic.Int32
			saved := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rg := r.Header.Get("Range")
				isFirst := strings.HasPrefix(rg, "bytes=0-") && rg != "bytes=0-0"
				if rg != "bytes=0-0" && !isFirst && (r.URL.Path == "/1" || !c.recovers) {
					<-saved // 等第一段记入断点后再拒绝
					w.WriteHeader(http.StatusForbidden)
					return
				}
				if isFirst {
					firstChunk.Add(1)
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
			}))
			defer server.Close()
			dir := t.TempDir()
			withConfig(t, "output = "+dir+"\n")
			go func() {
				for {
					if found, _ := filepath.Glob(filepath.Join(dir, "*.resume")); len(found) > 0 || t.Context().Err() != nil {
						close(saved)
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
			var out, log bytes.Buffer
			code := Run(extractor.NewRegistry(nil, renewingSite{server.URL, &calls}), []string{"example.com/clip"}, &out, &log)
			if code != c.code || int(calls.Load()) != c.extracted || firstChunk.Load() != 1 {
				t.Fatalf("exit %d, resolved %d times, first chunk fetched %d times: %s", code, calls.Load(), firstChunk.Load(), log.String())
			}
			if c.recovers {
				if got, err := os.ReadFile(strings.TrimSpace(out.String())); err != nil || !bytes.Equal(got, body) {
					t.Errorf("content mismatch: %v", err)
				}
			}
		})
	}
}

// partialSite 模拟站点这次只给一档画质。
type partialSite struct{ url string }

func (partialSite) Name() string        { return "Test" }
func (partialSite) Match(*url.URL) bool { return true }
func (s partialSite) Extract(context.Context, *extractor.Env, *url.URL) (*media.Media, error) {
	return &media.Media{Site: "Test", ID: "clip", Title: "clip", PartialFormats: true, Formats: []media.Format{
		{ID: "play", Kind: media.AV, Protocol: media.HTTPS, Ext: "mp4", Width: 1920, Height: 1080, URL: s.url + "/clip.mp4"},
	}}, nil
}

func TestPartialFormatsWarn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "video") }))
	defer server.Close()
	t.Setenv("LC_ALL", "C")
	reg := extractor.NewRegistry(nil, partialSite{server.URL})
	const note = "not all "
	for _, c := range []struct {
		args []string
		warn bool
	}{
		{nil, true},
		{[]string{"--quality", "low"}, true},
		{[]string{"-f", "play"}, false},
	} {
		var out, log bytes.Buffer
		args := append([]string{"example.com/clip", "-o", t.TempDir()}, c.args...)
		if code := Run(reg, args, &out, &log); code != 0 || strings.Contains(log.String(), note) != c.warn || strings.Contains(out.String(), note) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.args, code, out.String(), log.String())
		}
	}
	var out bytes.Buffer
	if Run(reg, []string{"info", "example.com/clip"}, &out, io.Discard); !strings.Contains(out.String(), "1080p ("+note) {
		t.Errorf("info: %s", out.String())
	}
}
