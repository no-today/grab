// cli 模块的 Tab 补全源。
// 只读本机状态（浏览器配置、环境变量、剪贴板），不发网络请求，失败时返回空候选而不报错。
package cli

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/no-today/grab/internal/browsercookie"
)

const noFiles = cobra.ShellCompDirectiveNoFileComp

// clipboardTimeout 约束读剪贴板的耗时，避免 Tab 卡顿。
const clipboardTimeout = 300 * time.Millisecond

// subLangs 是 --subs 的常用候选；all 选中全部字幕轨。
var subLangs = []string{
	"all\t" + helpText("全部字幕", "All subtitles"),
	"zh\tChinese (matches zh-Hans, zh-Hant, zh-CN…)",
	"zh-Hans\tSimplified Chinese",
	"zh-Hant\tTraditional Chinese",
	"en\tEnglish",
	"ja\tJapanese",
	"ko\tKorean",
	"es\tSpanish",
	"fr\tFrench",
	"de\tGerman",
	"pt\tPortuguese",
	"ru\tRussian",
	"ar\tArabic",
	"hi\tHindi",
	"vi\tVietnamese",
	"th\tThai",
	"id\tIndonesian",
	"it\tItalian",
	"tr\tTurkish",
}

var qualityChoices = []string{
	"high\t" + helpText("该视频的最高画质（默认）", "The best this video offers (default)"),
	"medium\t" + helpText("该视频的中间一档", "The middle of what this video offers"),
	"low\t" + helpText("该视频的最低画质", "The lowest this video offers"),
	"2160\t4K",
	"1440\t2K",
	"1080\t" + helpText("全高清", "Full HD"),
	"720\tHD",
	"480",
	"360",
}

func completeBrowser(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, c := range browsercookie.Choices() {
		out = append(out, c.Spec+"\t"+c.Label)
	}
	return out, noFiles
}

// completeProxy 提供环境变量中已配置的代理地址。
func completeProxy(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, k := range []string{"https_proxy", "HTTPS_PROXY", "http_proxy", "HTTP_PROXY", "all_proxy", "ALL_PROXY"} {
		if v := os.Getenv(k); v != "" && !slices.ContainsFunc(out, func(s string) bool { return strings.HasPrefix(s, v+"\t") }) {
			out = append(out, v+"\tfrom $"+k)
		}
	}
	return out, noFiles
}

// completeSubs 补全逗号分隔的语言列表：保留已输入的部分，去掉已选过的语言。
func completeSubs(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	cut := strings.LastIndex(toComplete, ",") + 1
	done, chosen := toComplete[:cut], splitList(toComplete[:cut])
	var out []string
	for _, l := range subLangs {
		code, _, _ := strings.Cut(l, "\t")
		if slices.Contains(chosen, code) || (code == "all" && (done != "" || cmd.Name() == "text")) {
			continue
		}
		out = append(out, done+l)
	}
	return out, noFiles | cobra.ShellCompDirectiveNoSpace
}

func completeQuality(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return qualityChoices, noFiles | cobra.ShellCompDirectiveKeepOrder
}

func completeDirs(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveFilterDirs
}

// completeURL 在剪贴板是一条未输入过的 http(s) 链接时提供它。
func completeURL(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	clip := clipboardURL()
	if clip == "" || slices.Contains(args, clip) || !strings.HasPrefix(clip, toComplete) {
		return nil, noFiles
	}
	return []string{clip + "\t" + helpText("来自剪贴板", "From clipboard")}, noFiles
}

// completeInput 用于也接受本地文件的命令：剪贴板没有链接时补全文件名。
func completeInput(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	out, _ := completeURL(cmd, args, toComplete)
	return out, cobra.ShellCompDirectiveDefault
}

func clipboardURL() string {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pbpaste").Output()
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(out))
	if strings.ContainsAny(s, " \n\t") || !(strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) {
		return ""
	}
	return s
}
