package recall

import "testing"

func TestStrongSupport(t *testing.T) {
	cases := []struct {
		name  string
		query string
		body  string
		want  bool
	}{
		{"numeric only", "8080", "8080", false},
		{"wrong identifier", "worker_v2 region release timeout policy", "worker_v1 region release timeout policy", false},
		{"long framed question", "Which service handles staged archive migration rollback after a failed deployment?", "staged archive migration rollback handles imports", true},
		{"empty", "", "payment_api timeout", false},
		{"empty body", "payment_api timeout", "", false},
		{"short exact", "payment_api timeout", "Fix payment_api timeout on checkout", true},
		{"short missing key", "payment_api timeout", "payment_api retry policy", false},
		{"stopwords and generic", "How to fix the error in api config", "error config", false},
		{"single meaningful", "timeout", "request timeout observed", false},
		{"single generic", "error", "error observed", false},
		{"identifier separator and case", "PAYMENT-API timeout", "payment_api timeout", true},
		{"identifier variant missing", "payment_api timeout", "payment_api_v2 timeout", false},
		{"identifier suffix variant", "retry_count", "retry_count_v2", false},
		{"long query enough", "payment_api timeout retry policy deployment", "payment_api timeout retry policy changed", true},
		{"long query OOV too high", "payment_api timeout retry policy deployment", "payment_api timeout retry changed", false},
		{"chinese exact", "支付接口超时", "支付接口超时已修复", true},
		{"chinese missing key", "支付接口超时", "支付接口异常已修复", false},
		{"chinese unrelated", "支付接口超时", "订单库存同步完成", false},
		{"chinese stop and generic", "请修复支付接口超时问题", "支付接口超时已修复", true},
		{"chinese generic only", "请修复系统配置问题", "系统配置已修复", false},
		{"mixed short", "请修复payment_api的timeout配置", "payment_api timeout 故障", true},
		{"duplicate query terms", "timeout timeout", "timeout seen", false},
	}
	for _, c := range cases {
		if got := supportedBy(supportQuery(c.query, ""), c.body); got != c.want {
			t.Errorf("%s: strongSupport(%q, %q) = %v, want %v", c.name, c.query, c.body, got, c.want)
		}
	}
}

func TestSupportExplicitScope(t *testing.T) {
	q := supportQuery("blue-widget service timeout", "blue-widget")
	if !supportedBy(q, "service timeout") {
		t.Fatal("project name became an evidence requirement")
	}
	if supportedBy(supportQuery("blue-widget", "blue-widget"), "blue-widget") {
		t.Fatal("project name alone counted as support")
	}
}

func TestGateDoesNotCombineIntentAndEvidence(t *testing.T) {
	task := "How many orbit_worker retries?"
	bodies := []string{"orbit_worker retries are configurable.", "Cache holds 25 entries."}
	for _, before := range []string{"retain", "reject"} {
		diag := ExperimentDiagnostics{Decision: before}
		applySupportGate(&diag, task, "", bodies)
		if diag.Decision != "reject" {
			t.Fatalf("%s: %v", before, diag)
		}
	}
	diag := ExperimentDiagnostics{Decision: "reject"}
	applySupportGate(&diag, task, "", []string{"orbit_worker retries up to 4 times."})
	if diag.Decision != "retain" {
		t.Fatal(diag)
	}
}
