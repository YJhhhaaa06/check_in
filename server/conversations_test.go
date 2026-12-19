package main

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeMessageContent(t *testing.T) {
	okCases := []struct {
		name string
		in   string
		want string
	}{
		{"普通文本", "你好", "你好"},
		{"去首尾空白", "  你好  ", "你好"},
		{"保留内部换行", " 第一行\n第二行 ", "第一行\n第二行"},
		{"2000个字符", strings.Repeat("好", 2000), strings.Repeat("好", 2000)},
		{"2000个emoji", strings.Repeat("😀", 2000), strings.Repeat("😀", 2000)},
	}
	for _, c := range okCases {
		got, err := normalizeMessageContent(c.in)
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
		wantMsg string
	}{
		{"空字符串", "", "消息不能为空"},
		{"纯空白", " \n\t ", "消息不能为空"},
		{"超过2000字", strings.Repeat("好", 2001), "消息过长（最多 2000 字）"},
		{"超过2000个emoji", strings.Repeat("😀", 2001), "消息过长（最多 2000 字）"},
	}
	for _, c := range errCases {
		if _, err := normalizeMessageContent(c.in); err == nil {
			t.Fatalf("%s: 期望报错，实际通过", c.name)
		} else if err.Error() != c.wantMsg {
			t.Fatalf("%s: 期望错误 %q，得到 %q", c.name, c.wantMsg, err.Error())
		}
	}
}

func TestCanRecallBoundary(t *testing.T) {
	created := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"刚发送", created, true},
		{"1秒后", created.Add(time.Second), true},
		{"恰好120秒", created.Add(120 * time.Second), true},
		{"120秒同秒内", created.Add(120*time.Second + 999*time.Millisecond), true},
		{"过121秒整", created.Add(121 * time.Second), false},
		{"121秒后", created.Add(122 * time.Second), false},
	}
	for _, c := range cases {
		if got := canRecall(created, c.now); got != c.want {
			t.Fatalf("%s: 期望 %v，得到 %v", c.name, c.want, got)
		}
	}
}

func TestChatPair(t *testing.T) {
	low, high := chatPair(5, 3)
	if low != 3 || high != 5 {
		t.Fatalf("期望 (3,5)，得到 (%d,%d)", low, high)
	}
	low, high = chatPair(3, 5)
	if low != 3 || high != 5 {
		t.Fatalf("期望 (3,5)，得到 (%d,%d)", low, high)
	}
	low, high = chatPair(2, 2)
	if low != 2 || high != 2 {
		t.Fatalf("期望 (2,2)，得到 (%d,%d)", low, high)
	}
}

func TestNormalizeClientMsgID(t *testing.T) {
	got, err := normalizeClientMsgID("  abc-123  ")
	if err != nil || got != "abc-123" {
		t.Fatalf("期望去空白保留 abc-123，得到 %q, %v", got, err)
	}
	if got, err := normalizeClientMsgID("   "); err != nil || got != "" {
		t.Fatalf("空串应返回空，得到 %q, %v", got, err)
	}
	if _, err := normalizeClientMsgID(strings.Repeat("a", 65)); err == nil {
		t.Fatal("超过 64 个字符应报错")
	}
	if _, err := normalizeClientMsgID(strings.Repeat("a", 64)); err != nil {
		t.Fatalf("64 个字符应通过，得到 %v", err)
	}
}

func TestParseDBUTC(t *testing.T) {
	got, err := parseDBUTC("2026-12-19 00:00:00")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("期望 %v，得到 %v", want, got)
	}
	if unix := dbUnixFromUTC("2026-12-19 00:00:00"); unix != want.Unix() {
		t.Fatalf("期望 Unix %d，得到 %d", want.Unix(), unix)
	}
}
