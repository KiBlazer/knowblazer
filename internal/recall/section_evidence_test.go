package recall

import "testing"

func TestSectionEvidenceSynthetic(t *testing.T) {
	cases := []struct {
		name, query, project, body string
		strong, incompatible       bool
	}{
		{"relevant", "retry_count backoff policy", "", "retry_count backoff policy uses exponential backoff.", true, false},
		{"unrelated", "cache_ttl expiry", "", "The payment worker validates signatures.", false, false},
		{"generic ambiguity", "How to fix the error in api config", "", "error config", false, false},
		{"empty", "", "", "retry_count", false, false},
		{"scope compatible", "deploy env prod yaml", "atlas", "project: atlas\n\nDeploy reads deploy/env/prod.yaml.", true, false},
		{"scope conflict", "deploy env prod yaml", "atlas", "project: beacon\n\nDeploy reads deploy/env/prod.yaml.", false, true},
		{"scope list match", "deploy env prod yaml", "atlas", "scope: [project:beacon, project:atlas]\n\nDeploy reads deploy/env/prod.yaml.", true, false},
		{"scope no project", "deploy env prod yaml", "", "project: beacon\n\nDeploy reads deploy/env/prod.yaml.", true, false},
		{"obsolete current", "retry limit for checkout", "", "This guidance is obsolete: checkout retry limit was 3.", false, true},
		{"retracted current", "cache_ttl value", "", "Status: retracted\n\ncache_ttl was 30.", false, true},
		{"zh stale", "缓存超时设置", "", "本条说明已废弃：缓存超时为 30 秒。", false, true},
		{"historical query", "历史 checkout retry limit", "", "This guidance is obsolete: checkout retry limit was 3.", true, false},
		{"missing numeric fact", "How many orbit_worker retries?", "", "orbit_worker retries are configurable.", false, true},
		{"present numeric fact", "How many orbit_worker retries?", "", "orbit_worker retries up to 4 times.", true, false},
		{"missing url fact", "What is the payment_api URL?", "", "payment_api URL is configured elsewhere.", false, true},
		{"explicit absence", "What is the payment_api timeout?", "", "The manual does not mention the payment_api timeout.", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			strong, incompatible := sectionEvidence(tc.query, tc.project, tc.body)
			if strong != tc.strong || incompatible != tc.incompatible {
				t.Fatalf("sectionEvidence() = %v,%v want %v,%v", strong, incompatible, tc.strong, tc.incompatible)
			}
		})
	}
}

func TestSupportBilingualShortConversationalAndVariants(t *testing.T) {
	cases := []struct {
		name, query, body string
		want              bool
	}{
		{"zh short gap", "支付超时", "支付接口超时已修复", true},
		{"zh two char", "超时", "支付接口超时", true},
		{"zh conversational", "重试次数是多少？", "最大重试次数为 3", true},
		{"mixed short conversational", "请把 retry_count 改成多少？", "retry_count = 5", true},
		{"en short conversational", "Where is the retry limit configured?", "Retry limit is 5.", true},
		{"en single asked term", "What is the timeout?", "request timeout observed", true},
		{"en bare single stays weak", "timeout", "request timeout observed", false},
		{"path windows variant", `deploy\env\prod.yaml`, "deploy/env/prod.yaml", true},
		{"path leading dot", "./deploy/env/prod.yaml", "deploy/env/prod.yaml", true},
		{"path natural query", "which file is deploy env prod yaml", "deploy/env/prod.yaml", true},
		{"identifier camel", "CreateDocument", "create_document handles bindings", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sectionLexical(tc.query, "", tc.body)
			if got != tc.want {
				t.Fatalf("supportedBy(%q, %q) = %v want %v", tc.query, tc.body, got, tc.want)
			}
		})
	}
}
