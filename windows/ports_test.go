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
