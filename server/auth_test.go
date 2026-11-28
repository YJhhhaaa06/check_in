package main

import (
	"strings"
	"testing"
)

func TestNormalizeAccount(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"Test1@Example.com", "test1@example.com", false},
		{"  a.b+c@sub.example.cn  ", "a.b+c@sub.example.cn", false},
		{"a@b.c", "a@b.c", false},
		{"", "", true},
		{"not-an-email", "", true},
		{"a@b", "", true},
		{"a b@c.d", "", true},
		{"a@b.c d", "", true},
		{strings.Repeat("a", 125) + "@b.c", "", true},
	}
	for _, c := range cases {
		got, err := normalizeAccount(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("normalizeAccount(%q) 期望报错，实际返回 %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("normalizeAccount(%q) 意外报错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("normalizeAccount(%q) = %q, 期望 %q", c.in, got, c.want)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"1234567", true},
		{"12345678", false},
		{"密码密码密码密码", false},
		{strings.Repeat("a", 72), false},
		{strings.Repeat("a", 73), true},
	}
	for _, c := range cases {
		err := validatePassword(c.in)
		if c.wantErr && err == nil {
			t.Errorf("validatePassword(%q) 期望报错", c.in)
		}
		if !c.wantErr && err != nil {
			t.Errorf("validatePassword(%q) 意外报错: %v", c.in, err)
		}
	}
}
