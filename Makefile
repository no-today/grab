.PHONY: build check health install setup

GOBIN := $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)
# 写入第一个存在的 zsh site-functions 目录，可用 ZSH_COMP_DIRS 覆盖。
ZSH_COMP_DIRS ?= /opt/homebrew/share/zsh/site-functions /usr/local/share/zsh/site-functions
# 推荐配置只在用户尚无配置时写入，已有配置不覆盖。
CONFIG := $(or $(GRAB_CONFIG),$(or $(XDG_CONFIG_HOME),$(HOME)/.config)/grab/config)
# Skill 复制到已存在的 AI 工具目录（Claude Code、Codex、Agents 标准目录）。
SKILL_DIRS ?= $(HOME)/.claude/skills $(HOME)/.codex/skills $(HOME)/.agents/skills

build:
	go build -o bin/grab ./cmd/grab

install:
	go install ./cmd/grab
	@for d in $(ZSH_COMP_DIRS); do \
		if [ -d "$$d" ] && [ -w "$$d" ]; then \
			"$(GOBIN)/grab" completion zsh > "$$d/_grab" && echo "zsh completion: $$d/_grab"; break; \
		fi; \
	done
	@case ":$$PATH:" in *":$(GOBIN):"*) ;; *) echo "note: $(GOBIN) is not in PATH; add export PATH=\"$(GOBIN):\$$PATH\" to your shell profile";; esac

setup: install
	@if [ -e "$(CONFIG)" ]; then \
		echo "config: $(CONFIG) (kept as is; recommended settings: config.example)"; \
	else \
		mkdir -p "$(dir $(CONFIG))" && cp config.example "$(CONFIG)" && echo "config: $(CONFIG) (recommended settings, edit freely)"; \
	fi
	@for d in $(SKILL_DIRS); do \
		if [ -d "$$d" ]; then \
			mkdir -p "$$d/grab" && cp skills/grab/SKILL.md "$$d/grab/SKILL.md" && echo "skill: $$d/grab/SKILL.md"; \
		fi; \
	done
	@command -v whisper-cli >/dev/null || echo "note: grab text needs whisper.cpp for videos without subtitles (e.g. brew install whisper-cpp)"

check:
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)
	go vet ./...
	go vet -tags live ./internal/sites/all
	go test ./...

# 访问真实站点，检查解析和取流是否仍然有效。失败多半是站点改版；SKIP 表示本机或网络条件不足，结论未知。
health:
	go test -tags live -count=1 -v -run TestLive ./internal/sites/all
