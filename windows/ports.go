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

type portKey struct {
	protocol string
	port     int
}

func (p portKey) String() string { return fmt.Sprintf("%s:%d", p.protocol, p.port) }

var simpleManageRule = regexp.MustCompile(`^-A INPUT -p (tcp|udp)(?: -m (tcp|udp))? --dport ([0-9]+) -m comment --comment (?:"ASUS-Port-Opener-managed"|ASUS-Port-Opener-managed) -j ACCEPT$`)

func (r portRule) manageable(sshPort int) (portKey, bool) {
	p, e := portNumber(r.ports)
	m := simpleManageRule.FindStringSubmatch(r.raw)
	proto := strings.ToLower(r.protocol)
	k := portKey{proto, p}
	if e != nil || m == nil || r.chain != "INPUT" || proto != m[1] || (m[2] != "" && m[2] != proto) || r.ports != m[3] {
		return portKey{}, false
	}
	if proto == "tcp" && (p == sshPort || p == 22) {
		return portKey{}, false
	}
	return k, true
}

func closeFeedback(text string, expected []portKey) (string, error) {
	open := make(map[string]bool, len(expected))
	for _, m := range expected {
		open[m.String()] = true
	}
	var closed, unavailable []string
	done := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line == "QUERY_ALL=1" {
			break
		}
		if line == "CLOSE_DONE=1" {
			done = true
			continue
		}
		if strings.HasPrefix(line, "CLOSED=") || strings.HasPrefix(line, "UNAVAILABLE=") {
			typ, value, _ := strings.Cut(line, "=")
			token, _, _ := strings.Cut(value, " ")
			if !open[token] {
				return "", errors.New("路由器返回了无法验证的处理项")
			}
			delete(open, token)
			if typ == "CLOSED" {
				closed = append(closed, token)
			} else {
				_, reason, _ := strings.Cut(value, " ")
				labels := map[string]string{"ssh-protected": "SSH 管理端口受保护", "not-app-managed": "非本工具管理", "boot-hook-unreadable": "无法读取重启恢复脚本", "delete-failed": "删除失败", "cannot-confirm-removal": "无法确认已移除"}
				if label, ok := labels[reason]; ok {
					unavailable = append(unavailable, token+"（"+label+"）")
				} else {
					unavailable = append(unavailable, token+"（路由器未确认）")
				}
			}
		}
	}
	var rows []string
	if len(closed) > 0 {
		rows = append(rows, "已移除："+strings.Join(closed, "、"))
	}
	if len(unavailable) > 0 {
		rows = append(rows, "不可关闭："+strings.Join(unavailable, "、"))
	}
	if !done || len(open) > 0 {
		return strings.Join(rows, "\n"), errors.New("未能确认所有规则的处理结果；请重新查询")
	}
	return strings.Join(rows, "\n"), nil
}
