package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestPortValidation(t *testing.T) {
	for _, s := range []string{"", "0", "65536", "28000;id", "1\n", "+1", "-1", "２２"} {
		if _, e := portNumber(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"1", "65535", "28000", "00022"} {
		if _, e := portNumber(s); e != nil {
			t.Errorf("rejected %q", s)
		}
	}
	if _, e := command(request{action: "open", port: 28000, mode: "persistent; id"}); e == nil {
		t.Fatal("accepted unexpected mode")
	}
}

func TestSSHEndToEnd(t *testing.T) {
	_, host, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := ssh.NewSignerFromKey(host)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	loginSigner, _ := ssh.NewSignerFromKey(priv)
	block, e := ssh.MarshalPrivateKeyWithPassphrase(priv, "fixture", []byte("fixturepass"))
	if e != nil {
		t.Fatal(e)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if e = os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); e != nil {
		t.Fatal(e)
	}
	authn := make(chan string, 8)
	executed := make(chan string, 8)
	config := &ssh.ServerConfig{
		PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if m.User() != "fixture" || string(p) != "fixture" {
				return nil, os.ErrPermission
			}
			authn <- "password"
			return nil, nil
		},
		PublicKeyCallback: func(m ssh.ConnMetadata, p ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() != "fixture" || !bytes.Equal(p.Marshal(), loginSigner.PublicKey().Marshal()) {
				return nil, os.ErrPermission
			}
			authn <- "key"
			return nil, nil
		},
	}
	config.AddHostKey(hostSigner)
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		for {
			rc, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer rc.Close()
				_ = rc.SetDeadline(time.Now().Add(5 * time.Second))
				cn, chanStream, reqStream, e := ssh.NewServerConn(rc, config)
				if e != nil {
					return
				}
				defer cn.Close()
				go ssh.DiscardRequests(reqStream)
				for ch := range chanStream {
					c, reqs, e := ch.Accept()
					if e != nil {
						return
					}
					for req := range reqs {
						if req.Type != "exec" {
							_ = req.Reply(false, nil)
							continue
						}
						var x struct{ Command string }
						if ssh.Unmarshal(req.Payload, &x) != nil {
							return
						}
						_ = req.Reply(true, nil)
						content, e := io.ReadAll(c)
						if e != nil || !bytes.Equal(content, script) {
							return
						}
						executed <- x.Command
						if x.Command == "sh -s -- query-all" {
							_, _ = c.Write([]byte("QUERY_ALL=1\nINPUT 默认策略: DROP\nTCP 28000  [INPUT]\n  -A INPUT -p tcp --dport 28000 -j ACCEPT\nUDP 53  [INPUT]\n  -A INPUT -p udp --dport 53 -j ACCEPT\n匹配规则: 2 条\nQUERY_ALL_END=1\n"))
						} else {
							_, _ = c.Write([]byte("连接正常\n"))
						}
						_, _ = c.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						_ = c.Close()
						return
					}
				}
			}()
		}
	}()
	conf := t.TempDir()
	r := request{host: "127.0.0.1", login: "fixture", password: "fixture", action: "probe", sshPort: l.Addr().(*net.TCPAddr).Port, port: 28000}
	expectPrompt := func(host, fp string) bool {
		if host != l.Addr().String() || fp != ssh.FingerprintSHA256(hostSigner.PublicKey()) {
			t.Fatalf("unexpected host or fingerprint")
		}
		return true
	}
	never := func(_, _ string) bool { t.Error("trusted host should not prompt"); return false }
	if _, e = run(r, conf, func(_, _ string) bool { return false }); e == nil || !strings.Contains(e.Error(), "未确认") {
		t.Fatalf("unapproved: %v", e)
	}
	select {
	case <-authn:
		t.Fatal("auth attempted on unapproved host")
	default:
	}
	if v, e := run(r, conf, expectPrompt); e != nil || v != "连接正常" {
		t.Fatalf("probe: %q %v", v, e)
	}
	if <-executed != "sh -s -- probe" || <-authn != "password" {
		t.Fatal("wrong command or auth")
	}
	r.password, r.key, r.passphrase = "", keyPath, "fixturepass"
	r.action, r.port = "query", 0
	if result, err := run(r, conf, never); err != nil || !strings.Contains(result, "TCP 28000") || !strings.Contains(result, "UDP 53") {
		t.Fatalf("query: %q %v", result, err)
	}
	if <-executed != "sh -s -- query-all" || <-authn != "key" {
		t.Fatal("wrong query command or auth")
	}
	r.action, r.mode, r.port, r.protocol = "open", "temporary", 28000, "tcp"
	if _, e = run(r, conf, never); e != nil {
		t.Fatalf("open: %v", e)
	}
	if <-executed != "sh -s -- open 28000 temporary tcp" || <-authn != "key" {
		t.Fatal("wrong open command or auth")
	}
	r.protocol = "udp"
	if _, e = run(r, conf, never); e != nil {
		t.Fatalf("udp open: %v", e)
	}
	if <-executed != "sh -s -- open 28000 temporary udp" || <-authn != "key" {
		t.Fatal("wrong UDP open command or auth")
	}
	r.action = "close"
	r.selection = []portKey{{"tcp", 28000}, {"udp", 28000}}
	if _, e = run(r, conf, never); e != nil {
		t.Fatalf("close: %v", e)
	}
	if <-executed != "sh -s -- close tcp:28000 udp:28000" || <-authn != "key" {
		t.Fatal("wrong close command or auth")
	}

	pins, e := os.ReadDir(conf)
	if e != nil || len(pins) != 1 {
		t.Fatal("expected single pin")
	}
	if e = os.WriteFile(filepath.Join(conf, pins[0].Name()), []byte("SHA256:changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = run(r, conf, never); e == nil || !strings.Contains(e.Error(), "指纹已改变") {
		t.Fatalf("untrusted: %v", e)
	}
	select {
	case <-authn:
		t.Fatal("auth attempted on changed host")
	default:
	}
}

func TestQueryFailsWhenTruncated(t *testing.T) {
	if _, err := parsePortReport("QUERY_ALL=1\nTCP 28000"); err == nil {
		t.Fatal("accepted truncated response")
	}
}
