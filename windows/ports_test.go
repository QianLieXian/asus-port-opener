package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestLargePortReport(t *testing.T) {
	var b strings.Builder
	b.WriteString("QUERY_ALL=1\r\nINPUT 默认策略: DROP\r\n")
	for i := 28000; i < 28500; i++ {
		fmt.Fprintf(&b, "TCP %d  [INPUT]\r\n  -A INPUT -p tcp --dport %d -j ACCEPT\r\n", i, i)
	}
	b.WriteString("TCP 53,443,9000-9003  [USER_IN]\r\n  -A USER_IN -p tcp -m multiport --dports 53,443,9000:9003 -j ACCEPT\r\n")
	b.WriteString("UDP 28000-28010  [USER_IN]\r\n  -A USER_IN -p udp --dport 28000:28010 -j ACCEPT\r\n匹配规则: 502 条\r\nQUERY_ALL_END=1")
	r, e := parsePortReport(b.String())
	if e != nil || len(r.rows) != 502 || r.rows[499].ports != "28499" {
		t.Fatalf("large results: %d: %v", len(r.rows), e)
	}
	want := map[string]int{"TCP 28499": 1, "TCP 8443": 0, "udp 28005": 1, "tcp 9002": 1, "USER_IN": 2, "udp": 1, "": 502}
	for q, n := range want {
		got := 0
		for _, row := range r.rows {
			if row.matches(q) {
				got++
			}
		}
		if n != got {
			t.Errorf("%q got %d want %d", q, got, n)
		}
	}
}
func TestPortReportEmptyAndMalformed(t *testing.T) {
	valid := "QUERY_ALL=1\nINPUT 默认策略: ACCEPT\n未发现明确指定目标端口的 TCP/UDP 放行规则。\n匹配规则: 0 条\nQUERY_ALL_END=1"
	if r, e := parsePortReport(valid); e != nil || len(r.rows) != 0 || r.policy != "ACCEPT" {
		t.Fatalf("empty: %+v %v", r, e)
	}
	for _, bad := range []string{
		strings.Replace(valid, "QUERY_ALL_END=1", "", 1),
		strings.Replace(valid, "匹配规则: 0 条", "匹配规则: 1 条", 1),
		strings.Replace(valid, "匹配规则: 0 条", "UDP 1  [INPUT]\n匹配规则: 1 条", 1),
	} {
		if _, e := parsePortReport(bad); e == nil {
			t.Fatal("accepted incomplete/malformed report")
		}
	}
}
func TestShellOutputFixture(t *testing.T) {
	p := os.Getenv("PORT_REPORT_FIXTURE")
	if p == "" {
		t.Skip("no external fixture")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parsePortReport(string(b))
	if err != nil || len(r.rows) != 502 {
		t.Fatalf("actual shell fixture: %d %v", len(r.rows), err)
	}
	got := 0
	for _, row := range r.rows {
		if row.matches("TCP 28499") {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("latest rows: %d", got)
	}
}

func TestManageableRuleAdmissibility(t *testing.T) {
	fixture := func(proto, port, tag, chain string) portRule {
		return portRule{strings.ToUpper(proto), port, chain, fmt.Sprintf("-A %s -p %s -m %s --dport %s -m comment --comment %s -j ACCEPT", chain, proto, proto, port, tag)}
	}
	for _, row := range []portRule{
		fixture("tcp", "28000", "ASUS-Port-Opener-managed", "INPUT"),
		fixture("udp", "1025", `"ASUS-Port-Opener-managed"`, "INPUT"),
	} {
		if _, ok := row.manageable(1025); !ok {
			t.Errorf("expected to be manageable: %v", row)
		}
	}
	for _, row := range []portRule{
		fixture("tcp", "1025", `"ASUS-Port-Opener-managed"`, "INPUT"),
		fixture("tcp", "22", "ASUS-Port-Opener-managed", "INPUT"),
		fixture("udp", "28000", `"other --comment ASUS-Port-Opener-managed"`, "INPUT"),
		fixture("udp", "28000", "ASUS-Port-Opener-managed", "FIRMWARE"),
		fixture("tcp", "21116", "rustdesk", "INPUT"),
		fixture("tcp", "200-300", "ASUS-Port-Opener-managed", "INPUT"),
	} {
		if _, ok := row.manageable(1025); ok {
			t.Errorf("expected to be protected: %v", row)
		}
	}
}

func TestCloseStatusAndCommand(t *testing.T) {
	expected := []portKey{{"udp", 28000}, {"tcp", 21116}}
	show, e := closeFeedback("CLOSED=udp:28000\nUNAVAILABLE=tcp:21116 not-app-managed\nCLOSE_DONE=1\nQUERY_ALL=1", expected)
	if e != nil || !strings.Contains(show, "不可关闭") || !strings.Contains(show, "已移除") {
		t.Fatalf("%q %v", show, e)
	}
	if _, e = closeFeedback("CLOSED=udp:28000\nCLOSE_DONE=1", expected); e == nil {
		t.Fatal("accepted incomplete operation")
	}
	for _, bad := range [][]portKey{
		nil, {{"tcp", 22}}, {{"tcp", 1025}}, {{"udp; id", 28000}}, {{"udp", 65536}}, {{"udp", 5}, {"udp", 5}},
	} {
		if _, e := command(request{action: "close", sshPort: 1025, selection: bad}); e == nil {
			t.Fatalf("accepted invalid close %v", bad)
		}
	}
}
