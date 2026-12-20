package profile

import (
	"strings"
	"testing"
)

func TestNormalizeDisplayText(t *testing.T) {
	okCases := []struct {
		name string
		in   string
		want string
	}{
		{"普通昵称", "小明", "小明"},
		{"去首尾空白", "  小明 \t", "小明"},
		{"单字符", "a", "a"},
		{"24个汉字", strings.Repeat("好", 24), strings.Repeat("好", 24)},
		{"24个emoji", strings.Repeat("😀", 24), strings.Repeat("😀", 24)},
		{"内部空格保留", "小 明", "小 明"},
	}
	for _, c := range okCases {
		got, err := NormalizeDisplayText(c.in, "昵称")
		if err != nil {
			t.Fatalf("%s: 期望通过，得到错误 %v", c.name, err)
		}
		if got != c.want {
			t.Fatalf("%s: 期望 %q，得到 %q", c.name, c.want, got)
		}
	}

	errCases := []struct {
		name    string
		in      string
		label   string
		wantMsg string
	}{
		{"空字符串", "", "昵称", "昵称不能为空"},
		{"纯空白", "  \n\t ", "备注", "备注不能为空"},
		{"超过24个字符", strings.Repeat("好", 25), "昵称", "昵称最多 24 个字符"},
		{"换行符", "小\n明", "昵称", "昵称不能包含控制字符"},
		{"制表符", "小\t明", "备注", "备注不能包含控制字符"},
		{"NUL字符", "小\x00明", "昵称", "昵称不能包含控制字符"},
	}
	for _, c := range errCases {
		if _, err := NormalizeDisplayText(c.in, c.label); err == nil {
			t.Fatalf("%s: 期望报错，实际通过", c.name)
		} else if err.Error() != c.wantMsg {
			t.Fatalf("%s: 期望错误 %q，得到 %q", c.name, c.wantMsg, err.Error())
		}
	}
}
