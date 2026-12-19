// 根命令按链接下载视频、音频或字幕，info 复用同一套解析结果展示详情和清晰度。
package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/no-today/grab/internal/download"
	"github.com/no-today/grab/internal/media"
)

const defaultConnections = 4

func newInfo(g *globals, stdout, stderr io.Writer) *cobra.Command {
	var urls bool
	cmd := &cobra.Command{
		Use:               helpText("info 链接或文件", "info URL_OR_FILE"),
		Short:             helpText("查看视频详情、清晰度或播放列表，不下载文件。", "Show details, available quality levels or playlist entries without downloading."),
		Example:           helpText(`  grab info "链接"`, `  grab info "URL"`),
		Args:              usageArgs(cobra.ExactArgs(1)),
		ValidArgsFunction: completeInput,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			bar := g.progress(stderr)
			bar.resolving(oneURL(args), 1, 1)
			m, err := describeInput(ctx, g, oneURL(args))
			bar.finish()
			if err != nil {
				return err
			}
			if g.json || urls {
				if !urls {
					m = withoutLinks(m)
				}
				return printJSON(stdout, m)
			}
			printInfo(stdout, m)
			return nil
		},
	}
	cmd.Flags().BoolVar(&urls, "urls", false, helpText("在 JSON 中包含临时下载链接和请求头（请勿分享）", "Include temporary download links and headers in JSON. Keep this private."))
	return cmd
}

// describeInput 读出本地文件的信息，或解析链接。
func describeInput(ctx context.Context, g *globals, arg string) (*media.Media, error) {
	if ok, err := localFile(arg); err != nil {
		return nil, err
	} else if ok {
		return (&download.Downloader{}).Local(ctx, arg)
	}
	env, err := g.env(ctx)
	if err != nil {
		return nil, err
	}
	return g.reg.Extract(ctx, env, arg)
}

// withoutLinks 去掉流与字幕的签名直链和请求头：它们体积大、很快过期，且常含本机出口 IP。
func withoutLinks(m *media.Media) *media.Media {
	c := *m
	c.Headers = nil
	c.Formats = slices.Clone(m.Formats)
	for i := range c.Formats {
		c.Formats[i].URL, c.Formats[i].Headers = "", nil
	}
	c.Subtitles = slices.Clone(m.Subtitles)
	for i := range c.Subtitles {
		c.Subtitles[i].URL = ""
	}
	return &c
}

func downloadFlags(fs *pflag.FlagSet, o *downloadOptions) {
	fs.BoolVar(&o.spec.AudioOnly, "audio", false, helpText("只下载音频", "Download audio only"))
	fs.StringVarP(&o.dir, "output", "o", ".", helpText("保存到指定目录，如 `~/Movies`", "Save to a folder, e.g. `~/Movies`"))
	fs.Var(&o.spec.Quality, "quality", helpText("画质 `high`、medium、low，按每个视频实有的清晰度取高中低，或指定 720 等数值", "Pick `high`, medium or low from what each video offers, or a number such as 720"))
	fs.StringVar(&o.subs, "subs", "", helpText("下载字幕，如 `zh,en`，all 表示全部，\"\" 表示不下载", "Include subtitles, e.g. `zh,en`, all for all languages, or \"\" for none"))
	fs.BoolVar(&o.subsOnly, "subs-only", false, helpText("只下载字幕，未设置语言时下载全部", "Download subtitles only, all languages unless specified"))
	fs.BoolVar(&o.embed, "embed-subs", false, helpText("把字幕放进 MP4，未设置语言时嵌入全部", "Embed subtitles in the MP4, all languages unless specified"))
	fs.IntVar(&o.limit, "limit", 0, helpText("只下载列表中的前 `N` 条", "Download the first `N` videos in a list"))
	fs.StringVarP(&o.spec.Format, "format", "f", "", helpText("指定 grab info --json 中的格式 `ID`", "Select a format `ID` from grab info --json"))
}

func newDownload(g *globals, stdout, stderr io.Writer) *cobra.Command {
	var o downloadOptions
	cmd := &cobra.Command{
		Use:               helpText("grab 链接...", "grab URL..."),
		Short:             helpText("下载视频、音频或字幕", "Download video, audio or subtitles"),
		Example:           quickStart(),
		Args:              downloadArgs,
		ValidArgsFunction: completeURL,
		RunE: func(cmd *cobra.Command, args []string) error {
			explicit := cmd.Flags().Changed("subs")
			if o.spec.AudioOnly && !o.subsOnly {
				o.embed = false
				if !explicit {
					o.subs = ""
				}
			}
			if !explicit && o.subs == "" && (o.subsOnly || o.embed) {
				o.subs = download.AllSubtitles
			}
			if o.subsOnly && len(splitList(o.subs)) == 0 {
				return fmt.Errorf(helpText("%w: --subs-only 需要字幕语言，例如 --subs zh", "%w: --subs-only needs a language, e.g. --subs en"), errUsage)
			}
			return runDownload(cmd.Context(), g, o, args, cmd.InOrStdin(), stdout, stderr)
		},
	}
	if g.reg != nil {
		cmd.Long = helpText("支持 ", "Supported sites: ") + strings.Join(g.reg.Describe(), helpText("、", ", "))
	}
	downloadFlags(cmd.Flags(), &o)
	cmd.RegisterFlagCompletionFunc("subs", completeSubs)
	cmd.RegisterFlagCompletionFunc("quality", completeQuality)
	cmd.RegisterFlagCompletionFunc("output", completeDirs)
	cmd.RegisterFlagCompletionFunc("format", cobra.NoFileCompletions)
	return cmd
}

func runDownload(ctx context.Context, g *globals, o downloadOptions, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	urls, err := readURLs(args, stdin)
	if err != nil {
		return err
	}
	o.signedIn = g.cookies != "" || g.fromBrowser != ""
	env, err := g.env(ctx)
	if err != nil {
		return err
	}
	bar := g.progress(stderr)
	d := &download.Downloader{HTTP: env.HTTP, Connections: defaultConnections, Progress: bar.update}
	r := &runner{reg: g.reg, env: env, json: g.json, limit: o.limit, stdout: stdout, stderr: stderr, bar: bar}
	return r.run(ctx, urls, func(ctx context.Context, m *media.Media) (any, error) {
		files, err := fetch(ctx, d, m, o, bar)
		if err != nil {
			return nil, err
		}
		bar.finish()
		if !g.json {
			for _, f := range files {
				fmt.Fprintln(stdout, f)
			}
		}
		return saved{URL: m.PageURL, Site: m.Site, ID: m.ID, Title: m.Title, Files: files}, nil
	})
}

// saved 是下载时 --json 的单条成功记录。
type saved struct {
	URL   string   `json:"url"`
	Site  string   `json:"site"`
	ID    string   `json:"id"`
	Title string   `json:"title,omitempty"`
	Files []string `json:"files"`
}

type downloadOptions struct {
	spec     download.Spec
	subs     string
	subsOnly bool
	dir      string
	limit    int  // 列表只取前 N 条，0 为全部
	embed    bool // 字幕封装进视频文件，不留外挂文件
	signedIn bool // 带了登录 Cookie；决定缺字幕时是否提示登录
}

// fetch 按意图落盘一条 Media：先媒体，后字幕。请求了字幕但无匹配轨时只警告，不判失败。
func fetch(ctx context.Context, d *download.Downloader, m *media.Media, o downloadOptions, bar *progress) ([]string, error) {
	var files []string
	if !o.subsOnly {
		// 点名格式或只要音频时，缺少画质档位不影响结果。
		if m.PartialFormats && o.spec.Format == "" && !o.spec.AudioOnly {
			bar.warn(helpText("%s: 这次没给出全部画质，只有 %s。过一会儿重试可能有其他画质，重下前先删掉旧文件",
				"%s: not all quality levels were offered this time, only %s. Others may appear if you retry later; delete the saved file first"), m.Site, qualities(m.Formats))
		}
		out, err := d.Download(ctx, m, o.spec, o.dir)
		if err != nil {
			return out, err
		}
		files = out
	}
	langs := splitList(o.subs)
	if len(langs) == 0 {
		return files, nil
	}
	picked := download.PickSubtitles(m.Subtitles, langs)
	if missing := download.MissingLangs(m.Subtitles, langs); len(missing) > 0 {
		msg := fmt.Sprintf(helpText("没有 %s 字幕（可用字幕：%s）", "no subtitles in %s (this video has: %s)"), strings.Join(missing, ","), subtitleLangs(m))
		if !o.signedIn {
			msg += helpText("。部分站点登录后才显示字幕，见 --cookies-from-browser", ". Some sites list them only to signed-in users, see --cookies-from-browser")
		}
		if o.subsOnly && len(picked) == 0 {
			return nil, media.Errorf(media.ErrNotFound, m.Site, "%s", msg)
		}
		bar.warn("%s: %s", m.Site, msg)
	}
	if len(picked) == 0 {
		return files, nil
	}
	subs, err := d.Subtitles(ctx, m, picked, o.dir)
	if err != nil || !o.embed || len(files) != 1 {
		for _, s := range subs {
			files = append(files, s.Path)
		}
		return files, err
	}
	if err := d.Embed(ctx, files[0], subs, m.Duration.D()); err != nil {
		if media.CodeOf(err) != media.ErrUnsupported {
			return files, err
		}
		bar.warn(helpText("%v，字幕已单独保存", "%v. Subtitles kept as files"), err)
		for _, s := range subs {
			files = append(files, s.Path)
		}
	}
	return files, nil
}

func splitList(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
