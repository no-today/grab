package subtitle

import (
	"testing"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

func TestDecode(t *testing.T) {
	const (
		zhHans = "1\r\n00:00:01,000 --> 00:00:02,000\r\n你是不是在说我没有来过这个地方？他们都到了，就是你不在。"
		zhHant = "你是不是在說我沒有來過這個地方？他們都到了，就是你不在。"
		ko     = "그 사람은 이제 여기에 없다고 했어. 나는 아직도 그를 기다리고 있다."
		ja     = "彼はもうここにはいないと言っていたけど、私はまだ待っているのです。"
	)
	for _, c := range []struct {
		name string
		enc  encoding.Encoding
		text string
	}{
		{"GBK", simplifiedchinese.GBK, zhHans},
		{"Big5", traditionalchinese.Big5, zhHant},
		{"EUC-KR", korean.EUCKR, ko},
		{"Shift_JIS", japanese.ShiftJIS, ja},
		{"UTF-16LE", unicode.UTF16(unicode.LittleEndian, unicode.UseBOM), zhHans},
		{"UTF-16BE", unicode.UTF16(unicode.BigEndian, unicode.UseBOM), zhHans},
		{"UTF-8 BOM", unicode.UTF8BOM, zhHans},
		{"UTF-8", unicode.UTF8, zhHans},
	} {
		raw, err := c.enc.NewEncoder().Bytes([]byte(c.text))
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got, ok := Decode(raw); !ok || got != c.text {
			t.Errorf("%s: ok %v, %q", c.name, ok, got)
		}
	}
	// 认不出时不猜：Windows-1252 法文。
	if got, ok := Decode([]byte("d\xe9j\xe0 vu, \xe7a va \xeatre tr\xe8s bien")); ok {
		t.Errorf("guessed %q", got)
	}
}
