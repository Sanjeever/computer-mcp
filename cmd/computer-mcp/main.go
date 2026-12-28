package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/Sanjeever/computer-mcp/internal/i18n"
	"github.com/Sanjeever/computer-mcp/internal/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	flags := flag.NewFlagSet("computer-mcp", flag.ContinueOnError)
	lang := flags.String("lang", os.Getenv("COMPUTER_MCP_LANG"), "Language / 语言: en, zh-CN (default en)")
	showVersion := flags.Bool("version", false, "Print version / 显示版本")
	tools := flags.String("tools", "core", "MCP tools / 工具集: core, all")
	visual := flags.Bool("visual", false, "Windows image coordinates and automatic visual feedback / Windows 图片坐标和自动画面反馈")
	session := flags.String("windows-session", "inherit", "Require Windows privileges / 检查 Windows 会话权限: inherit, standard, elevated")
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	catalog, err := i18n.Load(*lang)
	if err != nil {
		return err
	}
	if *session != "inherit" {
		if *session != "standard" && *session != "elevated" {
			return fmt.Errorf("%s", catalog.Text("invalid_session"))
		}
		if !desktop.MatchesWindowsSession(*session == "elevated") {
			return fmt.Errorf("%s (%s)", catalog.Text("session_mismatch"), *session)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	create := server.NewEngine
	if *visual {
		if runtime.GOOS != "windows" {
			return fmt.Errorf("%s", catalog.Text("visual_windows_only"))
		}
		create = server.NewVisualEngine
	}
	engine := create(ctx)
	defer engine.Close()
	open := server.New
	switch *tools {
	case "core":
	case "all":
		open = server.NewFull
	default:
		return fmt.Errorf("%s", catalog.Text("invalid_tools"))
	}
	err = open(version, catalog, engine).Run(ctx, &mcp.StdioTransport{})
	if ctx.Err() != nil {
		return nil
	}
	return err
}
