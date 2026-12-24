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
	"os/signal"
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
	if e := run(os.Args[1]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(cmd string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	conf := fs.String("config", "agent.yaml", "节点配置")
	reg := fs.String("registry", "registry", "注册表")
	root := fs.String("out", "", "静态元数据目录，须显式指定")
	dry := fs.Bool("dry-run", false, "预演")
	init := fs.Bool("init", false, "允许空历史首发")
	local := fs.Bool("test-loopback", false, "允许测试回环 HTTP")
	only := fs.String("project", "", "指定项目")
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
		fmt.Println("distributor validate | publish | sync | agent | verify | verify-dist | push | clean | health | version")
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
	case "verify-dist":
		idx, e := (dist.Publisher{Root: *root, Keys: keys}).Verify()
		if e == nil {
			show(idx)
		}
		return e
	case "validate", "publish", "push":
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
		p := dist.Publisher{Policy: pol, Root: *root, Keys: keys, Dry: *dry, Init: *init, Only: *only}
		if cmd == "push" {
			return p.Push(r)
		}
		if b := dist.Key(os.Getenv("DIST_SIGN_SEED")); len(b) == 32 {
			p.Private = ed25519.NewKeyFromSeed(b)
			p.Keys = append(keys, base64.StdEncoding.EncodeToString(p.Private[32:]))
		}
		idx, e := p.Publish(r)
		show(idx)
		return e
	case "sync", "agent", "verify", "clean":
		c, e := dist.ReadConfig(*conf)
		if e != nil {
			return e
		}
		a, e := dist.New(c)
		if e != nil {
			return e
		}
		if cmd == "clean" {
			v, e := dist.Cleanup(c, *dry)
			show(v)
			return e
		}
		if cmd == "agent" {
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return a.Run(ctx)
		}
		if cmd == "sync" {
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
