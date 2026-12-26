package main

import (
	"context"
	"crypto/ed25519"
	"distributor/internal/dist"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "使用 distributor help 查看帮助")
		os.Exit(2)
	}
	if os.Args[1] == "--repo" || strings.HasPrefix(os.Args[1], "--repo=") {
		os.Args = append([]string{os.Args[0], "agent"}, os.Args[1:]...)
	}
	if e := run(os.Args[1]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(cmd string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	defaultConfig := os.Getenv("DIST_CONFIG")
	if defaultConfig == "" {
		defaultConfig = "agent.yaml"
	}
	conf := fs.String("config", defaultConfig, "节点配置")
	repo := fs.String("repo", os.Getenv("DIST_REPO"), "公开分发仓库 owner/repo")
	nodeDefault := os.Getenv("DIST_NODE")
	if cmd == "push" || cmd == "clean-v2" {
		nodeDefault = ""
	}
	node := fs.String("node", nodeDefault, "已登记的节点 ID")
	pub := fs.String("public-key", os.Getenv("DIST_PUBLIC_KEY"), "固定发布公钥")
	data := fs.String("data", "/data", "仓库模式数据目录")
	https := fs.Bool("https", false, "在仓库模式使用 Caddy 自动签发证书")
	reg := fs.String("registry", "registry", "注册表")
	root := fs.String("out", "", "静态元数据目录，须显式指定")
	dry := fs.Bool("dry-run", false, "预演")
	confirm := fs.String("confirm", "", "clean-v2 预演返回的清理范围摘要，缺省只预演")
	init := fs.Bool("init", false, "允许空历史首发")
	local := fs.Bool("test-loopback", false, "允许测试回环 HTTP")
	archive := fs.String("archive", "", "整包 ZIP 输出路径")
	proxy := fs.String("github-proxy", os.Getenv("DIST_GITHUB_PROXY"), "GitHub 公开附件加速地址")
	protocol := "v2"
	if cmd == "publish" {
		fs.StringVar(&protocol, "protocol", "v2", "发布协议 v2 或 v1（手动指定项目）")
	}
	only := fs.String("project", "", "指定项目")
	skipCurrent := fs.Bool("if-changed", false, "推送时跳过已就绪的相同版本")
	health := fs.String("health-url", "http://127.0.0.1:8080/healthz", "存活检查地址")
	fs.Bool("json", true, "输出 JSON 摘要")
	fs.Parse(os.Args[2:])
	show := func(v any) { fmt.Println(string(dist.JSON(v))) }
	hosts := strings.Split(os.Getenv("DIST_HOSTS"), ",")
	pol := dist.Policy{Hosts: hosts, Local: *local}
	if *local {
		pol.API = os.Getenv("DIST_TEST_API")
	}
	keys := strings.Fields(os.Getenv("DIST_PUBLIC_KEYS"))
	switch cmd {
	case "help", "--help", "-h":
		fmt.Println("distributor validate | publish | sync | agent | verify | verify-dist | bundle | push | clean | clean-v2 | health | version")
		fs.PrintDefaults()
	case "version":
		fmt.Println(version)
	case "health":
		c := http.Client{Timeout: 3 * time.Second}
		r, e := c.Get(*health)
		if e != nil {
			return e
		}
		r.Body.Close()
		if r.StatusCode != 204 {
			return errors.New("未存活")
		}
	case "bundle":
		if *archive == "" || *root == "" || *only == "" {
			return errors.New("需要 --archive、--out 和 --project")
		}
		return (dist.Publisher{Policy: pol, Root: *root, Keys: keys}).Bundle(*only, *archive)
	case "clean-v2":
		if *root == "" || *only == "" {
			return errors.New("需要 --out 和 --project")
		}
		var a *dist.Agent
		if *node == "" {
			c, err := dist.ReadConfig(*conf)
			if err != nil {
				return err
			}
			a, err = dist.New(c)
			if err != nil {
				return err
			}
			if len(keys) == 0 {
				keys = c.Keys
			}
		}
		plan, err := (dist.Publisher{Policy: pol, Root: *root, Keys: keys, Only: *only, Dry: *dry}).CleanupV2(*node, a, *confirm)
		if err == nil {
			show(plan)
		}
		return err
	case "verify-dist":
		idx, e := (dist.Publisher{Root: *root, Keys: keys}).Verify()
		if e == nil {
			show(idx)
		}
		return e
	case "validate", "publish", "push":
		if cmd == "push" && *node != "" {
			if *root == "" {
				return errors.New("需要 --out")
			}
			return (dist.Publisher{Policy: pol, Root: *root, Keys: keys, Dry: *dry, Only: *only, SkipCurrent: *skipCurrent}).PushSigned(*node)
		}
		r, e := dist.Load(*reg, pol)
		if e != nil {
			return e
		}
		if cmd == "validate" {
			show(map[string]int{"projects": len(r.Projects), "nodes": len(r.Nodes)})
			return nil
		}
		if *root == "" {
			return errors.New("需要 --out")
		}
		p := dist.Publisher{Repository: os.Getenv("GITHUB_REPOSITORY"), Policy: pol, Root: *root, Keys: keys, Dry: *dry, Init: *init, Only: *only}
		if cmd == "push" {
			p.SkipCurrent = *skipCurrent
			return p.Push(r)
		}
		if b := dist.Key(os.Getenv("DIST_SIGN_SEED")); len(b) == 32 {
			p.Private = ed25519.NewKeyFromSeed(b)
			p.Keys = append(keys, base64.StdEncoding.EncodeToString(p.Private[32:]))
		}
		if protocol == "v1" && *only == "" {
			return errors.New("手动发布 v1 需要 --project")
		}
		p.Protocol = protocol
		idx, e := p.PublishCatalog(r)
		show(idx)
		return e
	case "sync", "agent", "verify", "clean":
		if fs.NArg() != 0 {
			return errors.New("出现多余参数")
		}
		var a *dist.Agent
		var e error
		if *repo != "" {
			explicit := false
			fs.Visit(func(f *flag.Flag) {
				if f.Name == "config" {
					explicit = true
				}
			})
			if explicit {
				return errors.New("仓库模式不能同时指定 --config")
			}
			if raw := os.Getenv("DIST_HTTPS"); raw != "" && !*https {
				*https, e = strconv.ParseBool(raw)
				if e != nil {
					return errors.New("DIST_HTTPS 需要 true 或 false")
				}
			}
			o := dist.RepositoryOptions{GitHubProxy: *proxy, Repo: *repo, Node: *node, Data: *data, PublicKey: *pub, HTTPS: cmd == "agent" && *https}
			o.Site = os.Getenv("DIST_SITE")
			if extra := os.Getenv("DIST_EXTRA_HOSTS"); extra != "" {
				o.ExtraHosts = strings.Split(extra, ",")
			}
			if e = o.ReadLimits(os.Getenv); e != nil {
				return e
			}
			a, e = dist.NewRepository(o)
		} else {
			if *https || *node != "" {
				return errors.New("需要指定 DIST_REPO")
			}
			var c dist.Config
			c, e = dist.ReadConfig(*conf)
			if *proxy != "" {
				c.GitHubProxy = *proxy
			}
			if e == nil {
				a, e = dist.New(c)
			}
		}
		if e != nil {
			return e
		}
		if cmd == "clean" {
			v, e := dist.Cleanup(a.Config, *dry)
			show(v)
			return e
		}
		if cmd == "agent" {
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			if *https {
				return withHTTPS(ctx, a)
			}
			return a.Run(ctx)
		}
		if cmd == "sync" {
			if *dry {
				paths, err := a.PreviewRetention()
				if err == nil {
					show(map[string]any{"retire": paths})
				}
				return err
			}
			e = a.Sync()
		}
		show(a.Status())
		return e
	default:
		fmt.Fprintln(os.Stderr, "未知命令")
		os.Exit(2)
	}
	return nil
}

// Caddy receives only validated hostnames and a fixed loopback target.
// Restart it on a signed domain change or terminate both processes on failure.
func withHTTPS(parent context.Context, a *dist.Agent) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	agent := make(chan error, 1)
	go func() { agent <- a.Run(ctx) }()
	var done chan error
	var stop context.CancelFunc
	shutdown := func() {
		if stop != nil {
			stop()
			<-done
			stop = nil
		}
	}
	defer shutdown()
	for {
		select {
		case err := <-agent:
			return err
		case err := <-done:
			stop()
			stop = nil
			cancel()
			<-agent
			if parent.Err() != nil {
				return nil
			}
			return fmt.Errorf("Caddy 意外退出 (%v)", err)
		case names := <-a.Domains():
			shutdown()
			var err error
			stop, done, err = startCaddy(ctx, names)
			if err != nil {
				cancel()
				<-agent
				return err
			}
		}
	}
}

func startCaddy(ctx context.Context, names string) (context.CancelFunc, chan error, error) {
	child, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(child, "caddy", "run", "--config", "-", "--adapter", "caddyfile")
	cmd.Stdin = strings.NewReader("{\n admin off\n}\n" + names + " {\n reverse_proxy 127.0.0.1:8080\n}\n")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second

	if err := cmd.Start(); err != nil {
		stop()
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return stop, done, nil
}
