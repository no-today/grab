// archtest 模块，仓库的结构性硬门禁。
// go test ./... 即执行；不导出任何生产代码。
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/no-today/grab/"

// layers 声明每个包前缀允许依赖的内部包前缀。未列出的内部依赖一律违规。
var layers = map[string][]string{
	"internal/media":         {},
	"internal/scrape":        {},
	"internal/jsrt":          {},
	"internal/ytdlp":         {"internal/media"},
	"internal/httpx":         {"internal/media"},
	"internal/extractor":     {"internal/media", "internal/httpx", "internal/jsrt"},
	"internal/subtitle":      {"internal/media"},
	"internal/download":      {"internal/media", "internal/httpx", "internal/subtitle", "internal/matroska"},
	"internal/matroska":      {},
	"internal/sites":         {"internal/media", "internal/httpx", "internal/jsrt", "internal/scrape", "internal/extractor"},
	"internal/asr":           {"internal/media", "internal/subtitle"},
	"internal/transcript":    {"internal/media", "internal/subtitle", "internal/download", "internal/asr"},
	"internal/frame":         {"internal/media", "internal/httpx", "internal/download"},
	"internal/cli":           {"internal/media", "internal/httpx", "internal/jsrt", "internal/extractor", "internal/download", "internal/browsercookie", "internal/transcript", "internal/subtitle", "internal/webkit", "internal/ytdlp", "internal/frame", "internal/screen"},
	"internal/browsercookie": {},
	"internal/webkit":        {"internal/media", "internal/cocoa"},
	"internal/cocoa":         {},
	"internal/ocr":           {"internal/media", "internal/cocoa"},
	"internal/screen":        {"internal/media", "internal/subtitle", "internal/frame", "internal/ocr"},
	"cmd/grab":               {"internal/cli", "internal/sites/all", "internal/webkit"},
	"internal/archtest":      {},
}

// thirdParty 声明每个第三方模块允许出现的包前缀。标准库不受限；未列出的第三方模块一律违规。
var thirdParty = map[string][]string{
	"golang.org/x/sync":            {"internal/download", "internal/frame", "internal/matroska", "internal/screen"},
	"golang.org/x/text":            {"internal/subtitle"},
	"github.com/spf13/cobra":       {"internal/cli"},
	"github.com/spf13/pflag":       {"internal/cli"},
	"github.com/ebitengine/purego": {"internal/webkit", "internal/cocoa", "internal/ocr"},
}

func root(t *testing.T) string {
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// packages 返回 包目录(相对) → 非测试源文件名。
func packages(t *testing.T) map[string][]string {
	out := map[string][]string{}
	base := root(t)
	filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") || d.Name() == "bin" || d.Name() == "docs") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			rel, _ := filepath.Rel(base, filepath.Dir(p))
			out[rel] = append(out[rel], d.Name())
		}
		return nil
	})
	return out
}

// TestGEB：每个包目录有 L2，L2 列出目录内全部成员文件。
func TestGEB(t *testing.T) {
	base := root(t)
	for dir := range packages(t) {
		l2, err := os.ReadFile(filepath.Join(base, dir, "CLAUDE.md"))
		if err != nil {
			t.Errorf("%s: missing L2 CLAUDE.md", dir)
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(base, dir))
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || name == "CLAUDE.md" || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if !strings.Contains(string(l2), name) {
				t.Errorf("%s/CLAUDE.md: member %s not listed", dir, name)
			}
		}
	}
}

// TestLayers：内部依赖只沿 layers 声明的方向；站点包彼此零依赖。
func TestLayers(t *testing.T) {
	base := root(t)
	fset := token.NewFileSet()
	for dir, files := range packages(t) {
		allowed, ok := allowedFor(dir)
		if !ok {
			t.Errorf("%s: package not declared in layers", dir)
			continue
		}
		for _, f := range files {
			ast, err := parser.ParseFile(fset, filepath.Join(base, dir, f), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range ast.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if !strings.HasPrefix(path, module) {
					if path == "net/http" && strings.HasPrefix(dir, "internal/sites/") {
						t.Errorf("%s/%s imports net/http: sites send requests through env.HTTP", dir, f)
					}
					if !stdlib(path) && !thirdPartyOK(dir, path) {
						t.Errorf("%s/%s imports third-party %s", dir, f, path)
					}
					continue
				}
				dep := strings.TrimPrefix(path, module)
				if !permitted(dir, dep, allowed) {
					t.Errorf("%s/%s imports %s", dir, f, dep)
				}
			}
		}
	}
}

// stdlib 以首段不含点判定标准库包。
func stdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func thirdPartyOK(dir, path string) bool {
	for mod, dirs := range thirdParty {
		if path == mod || strings.HasPrefix(path, mod+"/") {
			for _, d := range dirs {
				if dir == d || strings.HasPrefix(dir, d+"/") {
					return true
				}
			}
			return false
		}
	}
	return false
}

func allowedFor(dir string) ([]string, bool) {
	best, found := "", false
	for prefix := range layers {
		if (dir == prefix || strings.HasPrefix(dir, prefix+"/")) && len(prefix) > len(best) {
			best, found = prefix, true
		}
	}
	return layers[best], found
}

func permitted(dir, dep string, allowed []string) bool {
	if strings.HasPrefix(dep, dir+"/") {
		return true // 自身子包，如 youtube/ejs
	}
	if dir == "internal/sites/all" && strings.HasPrefix(dep, "internal/sites/") {
		return true // 装配点列出全部站点
	}
	for _, a := range allowed {
		if dep == a || (strings.HasPrefix(dep, a+"/") && a != "internal/sites") {
			return true
		}
	}
	return false
}
