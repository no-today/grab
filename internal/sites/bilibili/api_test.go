package bilibili

import (
	"net/url"
	"testing"
	"time"
)

// 向量取自社区公开的 WBI 签名文档示例。
func TestWBISign(t *testing.T) {
	key := mixinKey("7cd084941338484aae1ad9425b84077c" + "4932caff0ff746eab6f01bf08b70ac45")
	if key != "ea1db124af3c7062474693fa704f4ff8" {
		t.Fatalf("mixin key = %s", key)
	}
	q := url.Values{"foo": {"114"}, "bar": {"514"}, "zab": {"1919810"}}
	got := wbiSign(q, key, time.Unix(1702204169, 0))
	if got.Get("w_rid") != "8f6f2b5b3d485fe1886cec6a0be8c5d4" {
		t.Fatalf("w_rid = %s", got.Get("w_rid"))
	}
}
