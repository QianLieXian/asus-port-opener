package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type portRule struct{ protocol, ports, chain, raw string }
type portReport struct {
	policy string
	rows   []portRule
}

var ruleLabel = regexp.MustCompile(`^(TCP|UDP) ([0-9,\-]+)  \[([^\]]+)\]$`)
var ruleCount = regexp.MustCompile(`^匹配规则: ([0-9]+) 条$`)

func parsePortReport(text string) (portReport, error) {
	var report portReport
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	active, complete, gotCount := false, false, false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if !active {
			if line == "QUERY_ALL=1" {
				active = true
			}
			continue
		}
		if line == "QUERY_ALL_END=1" {
			complete = true
			break
		}
		if line == "QUERY_ALL=1" {
			return report, errors.New("路由器返回了重复的查询起始标记")
		}
		if strings.HasPrefix(line, "INPUT 默认策略: ") {
			report.policy = strings.TrimPrefix(line, "INPUT 默认策略: ")
			continue
		}
		if m := ruleCount.FindStringSubmatch(line); m != nil {
			count, err := strconv.Atoi(m[1])
			if err != nil || count != len(report.rows) {
				return report, errors.New("路由器返回的规则条数不一致")
			}
			gotCount = true
			continue
		}
		if m := ruleLabel.FindStringSubmatch(line); m != nil {
			if gotCount || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "  -A ") {
				return report, errors.New("路由器返回的规则详情不完整")
			}
			i++
			report.rows = append(report.rows, portRule{m[1], m[2], m[3], strings.TrimSpace(lines[i])})
		}
	}
	if !complete || !gotCount || report.policy == "" {
		return report, errors.New("路由器返回的端口列表不完整，未显示为完整结果")
	}
	return report, nil
}
func (r portRule) caption() string {
	return fmt.Sprintf("%s   %s     [%s]", r.protocol, r.ports, r.chain)
}
func (r portRule) matches(query string) bool {
	hay := strings.ToLower(r.caption() + " " + r.raw)
	for _, term := range strings.Fields(strings.ToLower(query)) {
		if n, err := portNumber(term); err == nil {
			found := false
			for _, part := range strings.Split(r.ports, ",") {
				a, b, has := strings.Cut(part, "-")
				low, e := strconv.Atoi(a)
				if e != nil {
					continue
				}
				high := low
				if has {
					high, e = strconv.Atoi(b)
					if e != nil {
						continue
					}
				}
				if low <= n && n <= high {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		} else if !strings.Contains(hay, term) {
			return false
		}
	}
	return true
}
