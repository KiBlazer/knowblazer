package recall

import "testing"

func TestFactCompatibleShapes(t *testing.T) {
	cases := []struct {
		name, query, body string
		want              bool
	}{
		{"empty query", "", "anything", true},
		{"general fact", "What color is the sky?", "The sky is blue.", true},
		{"unrelated number allowed for non-numeric", "What color is the sky?", "The sky is blue in 2024.", true},
		{"english numeric present", "How many tests pass?", "There are 12 tests and all pass.", true},
		{"english numeric missing", "How many tests pass?", "The tests pass.", false},
		{"english numeric unrelated number", "How many tests pass?", "The team uses Go. Release 42 has issues.", false},
		{"chinese numeric present", "测试有多少个？", "共有 12 个测试通过。", true},
		{"chinese numeric missing", "测试有多少个？", "测试全部通过。", false},
		{"version present", "What version is the server?", "The server runs version 2.4.", true},
		{"version missing", "What version is the server?", "The release happened in 2024.", false},
		{"chinese version present", "这个版本是什么？", "当前版本为3。", true},
		{"chinese version missing", "这个版本是什么？", "已经完成发布。", false},
		{"url present", "What is the project URL?", "See https://example.test/project for details.", true},
		{"url missing", "What is the project URL?", "The project has 3 files.", false},
		{"chinese url present", "项目网址是什么？", "网址是 www.example.test。", true},
		{"chinese url missing", "项目网址是什么？", "项目已经完成。", false},
		{"explicit absence english", "What is the timeout?", "The manual does not mention the timeout.", false},
		{"explicit absence chinese", "超时时间是多少？", "文档未提及超时时间。", false},
		{"absence unrelated sentence", "What is the timeout?", "The timeout is 30 seconds. Other details are not mentioned.", true},
		{"absence overrides existing shape", "What version is it?", "Version 2 is not documented.", false},
		{"negative supported answer ok", "Is feature X supported?", "Feature X is not supported.", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := factCompatible(tc.query, tc.body); got != tc.want {
				t.Fatalf("factCompatible(%q, %q) = %v, want %v", tc.query, tc.body, got, tc.want)
			}
		})
	}
}
