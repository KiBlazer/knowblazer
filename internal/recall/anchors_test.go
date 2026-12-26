package recall

import "testing"

func TestSharedCorrectionAnchors(t *testing.T) {
	cases := []struct {
		name       string
		q, n, o, s string
		want       bool
	}{
		{"english", "Fix api-gateway timeout for the user", "Update api-gateway timeout after the error", "The api-gateway timeout issue", "payments", true},
		{"chinese", "请修复payment_api的timeout配置", "payment_api timeout 故障已修复", "检查 payment_api 的 timeout 问题", "订单", true},
		{"case", "API_V2 Retry_Count", "api_v2 retry_count", "Api_V2 RETRY_COUNT", "proj", true},
		{"boundary", "api timeout", "api-gateway timeout", "api timeout", "proj", false},
		{"duplicate", "cache_ttl cache_ttl", "cache_ttl cache_ttl", "cache_ttl", "proj", false},
		{"stopwords", "the and for api_v2", "the and for api_v2", "the and for api_v2", "proj", false},
		{"scope", "projA billing_api", "projA billing_api", "projA billing_api", "projA/sub", false},
		{"digits", "12345 api_v2", "12345 api_v2", "12345 api_v2", "proj", false},
		{"simple", "api timeout", "api timeout", "api timeout", "proj", false},
	}
	for _, c := range cases {
		if got := sharedCorrectionAnchors(c.q, c.n, c.o, c.s); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
