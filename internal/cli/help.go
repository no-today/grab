// 帮助、详情与用法提示跟随终端语言。两种语言共用命令定义和排版，避免各自维护一份选项表。
package cli

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"
)

// 终端没设置语言时才读 macOS 的系统偏好。
var macLocale = sync.OnceValue(func() string {
	out, _ := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
	return strings.TrimSpace(string(out))
})

func helpText(zh, en string) string {
	locale := cmp.Or(os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG"))
	if locale == "" && runtime.GOOS == "darwin" {
		locale = macLocale()
	}
	if i := strings.IndexAny(locale, "_-.@"); i >= 0 {
		locale = locale[:i]
	}
	if strings.EqualFold(locale, "zh") {
		return zh
	}
	return en
}

func quickStart() string {
	return helpText(`  grab "链接"          下载视频
  grab text "链接"     转成文字
  grab frame "链接"    生成一张画面概览图
  grab info "链接"     查看标题、时长、字幕和清晰度`,
		`  grab "URL"          Download a video
  grab text "URL"     Get a transcript
  grab frame "URL"    Preview the video in one image
  grab info "URL"     See details and available quality levels`)
}

func printHelp(cmd *cobra.Command, _ []string) {
	w := cmd.OutOrStdout()
	if cmd.Example == "" {
		// Cobra 自带的补全命令还要列出可选的 shell。
		fmt.Fprintln(w, cmd.Short)
		fmt.Fprint(w, cmd.UsageString())
		return
	}
	fmt.Fprintln(w, cmd.Example)
	fmt.Fprintln(w)
	heading := cmd.Short
	if !cmd.HasParent() {
		heading = helpText("下载选项", "Download options")
	}
	fmt.Fprintln(w, heading)
	flags := cmd.LocalNonPersistentFlags().FlagUsages()
	fmt.Fprintln(w, strings.ReplaceAll(flags, "(default ", helpText("(默认 ", "(default ")))
	if cmd.HasParent() {
		fmt.Fprintln(w, helpText("通用选项见 grab --help。", "See grab --help for shared options."))
		return
	}
	fmt.Fprintln(w, helpText("通用选项", "Shared options"))
	fmt.Fprintln(w, cmd.PersistentFlags().FlagUsages())
	fmt.Fprintln(w, cmd.Long)
	fmt.Fprintln(w, helpText("更多用法见 grab text --help、grab frame --help 或 grab info --help。",
		"See grab text --help, grab frame --help or grab info --help for more examples."))
}
