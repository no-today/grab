// text、frame 与 info 共用的本地文件参数识别：存在的文件直接打开，像路径却不存在的给出明确错误，其余按链接解析。
package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/no-today/grab/internal/media"
)

// mediaExts 用于认出写错的文件名：「meeting.mp4」不存在时不该当作网址去连。
var mediaExts = []string{".mp4", ".m4v", ".mkv", ".mov", ".webm", ".avi", ".mp3", ".m4a", ".wav", ".flac", ".aac", ".ogg", ".opus"}

// localFile 报告 arg 是否为已存在的文件；arg 明显是路径却不能用时返回错误。
func localFile(arg string) (bool, error) {
	st, err := os.Stat(arg)
	if err == nil && !st.IsDir() {
		return true, nil
	}
	path := filepath.IsAbs(arg) || strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "../") || strings.HasPrefix(arg, "~/")
	if !path && (strings.Contains(arg, "/") || !slices.Contains(mediaExts, strings.ToLower(filepath.Ext(arg)))) {
		return false, nil
	}
	if err == nil {
		return false, media.Errorf(media.ErrUnsupported, "", helpText("%s 是文件夹，请指定其中的文件", "%s is a folder; name the files in it"), arg)
	}
	return false, media.Errorf(media.ErrNotFound, "", helpText("找不到文件 %s", "no such file: %s"), arg)
}
