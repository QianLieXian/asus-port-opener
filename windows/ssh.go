package main

import (
	"bytes"
	"crypto/subtle"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

//go:embed router.sh
var script []byte

type request struct {
	host, login, password, key, passphrase, action, mode string
	sshPort, port                                        int
	protocol                                             string
	selection                                            []portKey
}

func portNumber(s string) (int, error) {
	if len(s) < 1 || len(s) > 5 {
		return 0, errors.New("端口必须是 1–65535 的数字")
	}
	for _, b := range []byte(s) {
		if b < '0' || b > '9' {
			return 0, errors.New("端口必须是 1–65535 的数字")
		}
	}
	v, e := strconv.Atoi(s)
	if e != nil || v == 0 || v > 65535 {
		return 0, errors.New("端口必须是 1–65535 的数字")
	}
	return v, nil
}

func command(r request) (string, error) {
	if r.action == "probe" {
		return "sh -s -- probe", nil
	}
	if r.action == "query" {
		return "sh -s -- query-all", nil
	}
	if r.action == "close" {
		if len(r.selection) == 0 || len(r.selection) > 128 {
			return "", errors.New("每次可关闭 1–128 条应用规则")
		}
		seen := map[portKey]bool{}
		keys := make([]string, 0, len(r.selection))
		for _, k := range r.selection {
			if (k.protocol != "tcp" && k.protocol != "udp") || k.port < 1 || k.port > 65535 || (k.protocol == "tcp" && (k.port == r.sshPort || k.port == 22)) || seen[k] {
				return "", errors.New("选择包含无效、重复或受保护规则")
			}
			seen[k] = true
			keys = append(keys, k.String())
		}
		return "sh -s -- close " + strings.Join(keys, " "), nil
	}
	if r.port < 1 || r.port > 65535 {
		return "", errors.New("目标端口无效")
	}
	if r.action == "open" && (r.mode == "temporary" || r.mode == "persistent") {
		if r.protocol != "tcp" && r.protocol != "udp" {
			return "", errors.New("协议必须是 TCP 或 UDP")
		}
		return fmt.Sprintf("sh -s -- open %d %s %s", r.port, r.mode, r.protocol), nil
	}
	return "", errors.New("未识别的操作")
}

func pinVerifier(path string, approve func(string, string) bool) ssh.HostKeyCallback {
	return func(host string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		previous, e := os.ReadFile(path)
		if e == nil {
			if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(string(previous))), []byte(fp)) == 1 {
				return nil
			}
			return errors.New("路由器 SSH 指纹已改变，已拒绝连接。请核对路由器身份或是否重置后再处理已保存的旧指纹")
		}
		if !errors.Is(e, os.ErrNotExist) {
			return fmt.Errorf("无法读取已保存的路由器指纹: %w", e)
		}
		if !approve(host, fp) {
			return errors.New("未确认路由器 SSH 指纹，连接取消")
		}
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return fmt.Errorf("指纹保存失败: %w", e)
		}
		_, e = f.WriteString(fp + "\n")
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			_ = os.Remove(path)
			return e
		}
		return nil
	}
}

type output struct {
	bytes.Buffer
	limit int
}

func (o *output) Write(p []byte) (int, error) {
	if n := o.limit - o.Len(); n > 0 {
		if n > len(p) {
			n = len(p)
		}
		_, _ = o.Buffer.Write(p[:n])
	}
	return len(p), nil
}

func run(r request, pinRoot string, approve func(string, string) bool) (string, error) {
	cmd, e := command(r)
	if e != nil {
		return "", e
	}
	host := strings.TrimPrefix(strings.TrimSuffix(r.host, "]"), "[")
	if host == "" || strings.ContainsAny(host, " /\\\t\r\n") || r.login == "" {
		return "", errors.New("请填写路由器主机和 SSH 用户名")
	}
	endpoint := net.JoinHostPort(host, strconv.Itoa(r.sshPort))
	methods := []ssh.AuthMethod{}
	if r.key != "" {
		pem, e := os.ReadFile(r.key)
		if e != nil {
			return "", fmt.Errorf("无法读取私钥: %w", e)
		}
		defer clear(pem)
		var signer ssh.Signer
		if r.passphrase == "" {
			signer, e = ssh.ParsePrivateKey(pem)
		} else {
			signer, e = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(r.passphrase))
		}
		if e != nil {
			return "", fmt.Errorf("无法解析私钥，请检查文件格式及口令: %w", e)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if r.password != "" {
		methods = append(methods, ssh.Password(r.password))
	}
	if len(methods) == 0 {
		return "", errors.New("请输入 SSH 密码或私钥文件路径")
	}
	name := fmt.Sprintf("%x", []byte(strings.ToLower(endpoint)))
	config := &ssh.ClientConfig{User: r.login, Auth: methods, HostKeyCallback: pinVerifier(filepath.Join(pinRoot, name+".pin"), approve)}
	raw, e := net.DialTimeout("tcp", endpoint, 6*time.Second)
	if e != nil {
		return "", fmt.Errorf("连接 SSH 失败: %w", e)
	}
	defer raw.Close()
	if e = raw.SetDeadline(time.Now().Add(70 * time.Second)); e != nil {
		return "", e
	}
	cn, ch, rs, e := ssh.NewClientConn(raw, endpoint, config)
	if e != nil {
		return "", fmt.Errorf("SSH 验证失败: %w", e)
	}
	c := ssh.NewClient(cn, ch, rs)
	defer c.Close()
	if e = raw.SetDeadline(time.Now().Add(25 * time.Second)); e != nil {
		return "", e
	}
	s, e := c.NewSession()
	if e != nil {
		return "", e
	}
	defer s.Close()
	stdout, stderr := &output{limit: 64 << 10}, &output{limit: 16 << 10}
	if r.action == "query" || r.action == "close" {
		stdout.limit = 2 << 20
	}
	s.Stdin = bytes.NewReader(script)
	s.Stdout, s.Stderr = stdout, stderr
	e = s.Run(cmd)
	report := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
	if e != nil {
		if r.action == "query" {
			return report, fmt.Errorf("查询未完成: %w", e)
		}
		return report, fmt.Errorf("操作未能确认完成，请先查询再重试: %w", e)
	}
	if r.action == "query" {
		_, e := parsePortReport(report)
		return report, e
	}
	return report, nil
}
