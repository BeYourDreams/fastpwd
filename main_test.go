//go:build windows

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseHotkey(t *testing.T) {
	mod, vk := parseHotkey("Ctrl+Alt+P")
	if mod != MOD_CONTROL|MOD_ALT || vk != 0x50 {
		t.Fatalf("Ctrl+Alt+P => mod=%#x vk=%#x", mod, vk)
	}
	if _, vk := parseHotkey("F1"); vk != VK_F1 {
		t.Fatalf("F1 => vk=%#x", vk)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	in := settings{X: 156, Y: 12, W: 640, H: 458, Show: "Ctrl+Alt+F2", Speed: 30, Sel: 2}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out settings
	if err := json.Unmarshal(b, &out); err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("roundtrip %#v -> %s -> %#v (%v)", in, b, out, err)
	}
	// 老格式（带已废弃的 f 数组）：未知字段直接忽略，不能报错
	const legacy = `{"x":234,"mod":3,"vk":80,"f":["a","b","c","d","copy","paste"]}`
	var old settings
	if err := json.Unmarshal([]byte(legacy), &old); err != nil {
		t.Fatal(err)
	}
	old.normalize()
	if old.Show != "Ctrl+Alt+P" || old.Speed != 10 || old.W < 560 {
		t.Fatalf("normalize 没兜底: %#v", old)
	}
}

func TestEntrySplit(t *testing.T) {
	const sep = "----"
	cases := []struct{ raw, text, note string }{
		{"user----pass----公司邮箱", "user----pass", "公司邮箱"},
		{"user----pass", "user", "pass"},
		{"onlytext", "onlytext", ""},
		{"a--------b", "a----", "b"},
	}
	for _, c := range cases {
		if got := splitEntry(c.raw, sep); got != (entry{Text: c.text, Note: c.note}) {
			t.Errorf("splitEntry(%q) = %#v, want %#v", c.raw, got, entry{Text: c.text, Note: c.note})
		}
	}
	if got := splitEntry("user----pass----备注", sep).raw(); got != "user----pass----备注" {
		t.Errorf("raw 还原失败: %q", got)
	}
	e := entry{Text: "abc"}
	if got := e.raw(); got != "abc" {
		t.Errorf("无备注不该加分隔符: %q", got)
	}
}

func TestReleaseJSON(t *testing.T) {
	const body = `{"tag_name":"v1.2.3","assets":[{"name":"notes.txt","browser_download_url":"u0"},{"name":"快速密码输入.exe","browser_download_url":"u1"}]}`
	var r release
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.TagName != "v1.2.3" || len(r.Assets) != 2 || !strings.HasSuffix(r.Assets[1].Name, ".exe") {
		t.Fatalf("解析失败: %#v", r)
	}
	if !newer("1.2.2", r.TagName) {
		t.Errorf("1.2.2 应该需要升级到 %s", r.TagName)
	}
}

func TestNewer(t *testing.T) {
	yes := [][2]string{{"1.0.0", "1.0.1"}, {"1.0.0", "v1.1"}, {"0.9", "1.0"}, {"1.2.3", "1.3"}, {"1.0", "1.0.1"}}
	no := [][2]string{{"1.0.1", "1.0.1"}, {"1.1", "1.0.9"}, {"dev", "1.0.0"}, {"1.0.0", ""}, {"", "1.0.0"}, {"1.0.0", "nightly"}}
	for _, c := range yes {
		if !newer(c[0], c[1]) {
			t.Errorf("newer(%q,%q) = false, want true", c[0], c[1])
		}
	}
	for _, c := range no {
		if newer(c[0], c[1]) {
			t.Errorf("newer(%q,%q) = true, want false", c[0], c[1])
		}
	}
}
