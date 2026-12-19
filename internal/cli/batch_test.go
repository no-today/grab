package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestReadURLs(t *testing.T) {
	got, err := readURLs([]string{"a.com/1", "-"}, strings.NewReader("# list\n b.com/2 \n\nc.com/3\n"))
	if err != nil || !slices.Equal(got, []string{"a.com/1", "b.com/2", "c.com/3"}) {
		t.Errorf("got %v err %v", got, err)
	}
	if _, err := readURLs([]string{"-"}, strings.NewReader("\n# only comments\n")); err == nil {
		t.Error("empty stdin accepted")
	}
}

// 错误手册与 Skill 文档里的退出码表必须与 exitCodes 一致。
func TestExitCodesDocumented(t *testing.T) {
	skill, err := os.ReadFile("../../skills/grab/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	manual, err := os.ReadFile("../../docs/errors.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := maps.Clone(exitCodes)
	documented[codeFailed] = exitFailed
	for code, exit := range documented {
		row := fmt.Sprintf("| %-4d | %-15s |", exit, code)
		if !strings.Contains(string(skill), row) {
			t.Errorf("SKILL.md lacks row %q", row)
		}
		if !strings.Contains(string(manual), fmt.Sprintf("| %d | `%s` |", exit, code)) {
			t.Errorf("docs/errors.md lacks exit %d (%s)", exit, code)
		}
	}
}
