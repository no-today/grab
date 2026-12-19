// youtube/ejs 子模块，唯一持有 YouTube 播放器 sig/n 挑战求解器。
// 升级只需替换两个 JS 文件。
// 内嵌 yt-dlp/ejs 0.9.0 的 lib.min.js 与 core.min.js（Unlicense，见 LICENSE）。
package ejs

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed lib.min.js
var lib string

//go:embed core.min.js
var core string

// Request 是一类挑战的批量输入。Type 为 "n" 或 "sig"。
type Request struct {
	Type       string   `json:"type"`
	Challenges []string `json:"challenges"`
}

// Response 与 Request 一一对应。Type 为 "result" 时 Data 为 挑战→答案 映射。
type Response struct {
	Type  string            `json:"type"`
	Data  map[string]string `json:"data"`
	Error string            `json:"error"`
}

// Output 是求解脚本 stdout 的 JSON 形态。
type Output struct {
	Type      string     `json:"type"`
	Error     string     `json:"error"`
	Responses []Response `json:"responses"`
}

// Script 组装求解脚本：lib 提供 meriyah 与 astring，core 定位并执行播放器中的变换函数。
func Script(player string, reqs []Request) (string, error) {
	input, err := json.Marshal(map[string]any{
		"type":     "player",
		"player":   player,
		"requests": reqs,
	})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(len(lib) + len(core) + len(input) + 512)
	b.WriteString(lib)
	b.WriteString("\nfunction require(name) { const r = (lib?.lib ?? lib)[name]; if (!r) throw 'Missing library: ' + name; return r; }\n")
	b.WriteString("if (typeof structuredClone !== 'function') { globalThis.structuredClone = x => JSON.parse(JSON.stringify(x)); }\n")
	b.WriteString(core)
	b.WriteString("\nconsole.log(JSON.stringify((jsc.default ?? jsc)(")
	b.Write(input)
	b.WriteString(")));\n")
	return b.String(), nil
}
