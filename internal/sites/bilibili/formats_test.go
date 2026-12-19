package bilibili

import "testing"

func TestStreamURLSkipsPCDN(t *testing.T) {
	pcdn := "https://b-abc.edge.mountaintoys.cn:4483/x.m4s?os=mcdn"
	mirror := "https://upos-sz-mirrorcos.bilivideo.com/x.m4s?os=cosbv"
	cases := []struct {
		v    map[string]any
		want string
	}{
		{map[string]any{"baseUrl": pcdn, "backupUrl": []any{mirror}}, mirror},
		{map[string]any{"base_url": pcdn, "backup_url": []any{pcdn, mirror}}, mirror},
		{map[string]any{"baseUrl": mirror, "backupUrl": []any{pcdn}}, mirror},
		{map[string]any{"baseUrl": "https://upos-hz-mirrorakam.akamaized.net/x.m4s"}, "https://upos-hz-mirrorakam.akamaized.net/x.m4s"},
		{map[string]any{"baseUrl": pcdn}, pcdn}, // 没有官方镜像时仍用主地址
		{map[string]any{"baseUrl": "https://cn-gd-01.bilivideo.com/x.m4s?os=mcdn", "backupUrl": []any{mirror}}, mirror},
	}
	for i, c := range cases {
		if got := streamURL(c.v); got != c.want {
			t.Errorf("case %d: got %s, want %s", i, got, c.want)
		}
	}
}
