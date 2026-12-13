package agyprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var (
	ErrCLISignedOut = errors.New("antigravity CLI signed out")
	cliUsageCommand = regexp.MustCompile(`(?m)^[ \t]*usage[ \t]+`)
	cliStatusEmail  = regexp.MustCompile(`^Signed in as ([^\s()<>@]+@[^\s()<>@]+)(?: \([^\r\n]*\))?$`)
)

// CLIQuotaClient 只调用 AGY 原生状态与额度子命令，不启动对话或自行读取凭据。
type CLIQuotaClient struct {
	path string
}

// NewCLIQuotaClient 仅在 macOS 查找固定安装位置，不执行工作区或 PATH 中的同名程序。
func NewCLIQuotaClient() *CLIQuotaClient {
	if runtime.GOOS != "darwin" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil
	}
	for _, path := range []string{filepath.Join(home, ".local", "bin", "agy"), "/opt/homebrew/bin/agy", "/usr/local/bin/agy"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return &CLIQuotaClient{path: path}
		}
	}
	return nil
}

// 两次身份取自同一个 CLI 安装，只有账号一致才返回本次额度。
func (c *CLIQuotaClient) FetchAccountAndQuota(ctx context.Context) (LSSandwichResult, error) {
	before, err := c.GetUserStatus(ctx)
	if err != nil {
		return LSSandwichResult{}, err
	}
	raw, err := c.run(ctx, "usage", "--json")
	if err != nil {
		return LSSandwichResult{}, err
	}
	summary, err := parseCLIQuota(raw)
	if err != nil {
		return LSSandwichResult{}, err
	}
	after, err := c.readStatus(ctx)
	if err != nil {
		return LSSandwichResult{}, err
	}
	if before.AccountIdentity() != after.AccountIdentity() {
		return LSSandwichResult{}, ErrAccountMismatch
	}
	return LSSandwichResult{Status: after, QuotaSummary: summary}, nil
}

func (c *CLIQuotaClient) GetUserStatus(ctx context.Context) (LSUserStatus, error) {
	// 旧版可能将未知子命令当作提示词。先看公开帮助，绝不回退到 -p /usage。
	help, err := c.run(ctx, "--help")
	if err != nil || !cliUsageCommand.Match(help) {
		return LSUserStatus{}, ErrLSUnavailable
	}
	login, err := c.run(ctx, "help", "login")
	if err != nil || !bytes.Contains(login, []byte("--status")) {
		return LSUserStatus{}, ErrLSUnavailable
	}
	return c.readStatus(ctx)
}

func (c *CLIQuotaClient) readStatus(ctx context.Context) (LSUserStatus, error) {
	raw, err := c.run(ctx, "login", "--status")
	if err != nil {
		return LSUserStatus{}, err
	}
	m := cliStatusEmail.FindStringSubmatch(strings.TrimSuffix(strings.TrimSpace(string(raw)), "."))
	if len(m) == 0 {
		return LSUserStatus{}, ErrLSUnavailable
	}
	return LSUserStatus{Email: strings.ToLower(m[1])}, nil
}

type cliOutput struct {
	buf bytes.Buffer
}

func (out *cliOutput) Write(p []byte) (int, error) {
	if out.buf.Len()+len(p) > 512<<10 {
		return 0, ErrLSUnavailable
	}
	return out.buf.Write(p)
}

func (c *CLIQuotaClient) run(ctx context.Context, args ...string) ([]byte, error) {
	if c == nil || !filepath.IsAbs(c.path) || ctx.Err() != nil {
		return nil, ErrLSUnavailable
	}
	timeout := lsCallTimeout
	if args[0] == "usage" {
		// usage 会访问远端额度服务，仍受上层刷新任务的截止时间限制。
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"AGY_CLI_DISABLE_AUTO_UPDATE=true", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	for _, key := range []string{"HOME", "USER", "LOGNAME", "TMPDIR", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "SSL_CERT_FILE", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.WaitDelay = time.Second
	var out cliOutput
	cmd.Stdout = &out
	if args[0] == "--help" || args[0] == "help" {
		cmd.Stderr = &out
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ErrLSUnavailable
	}
	if err != nil {
		// login --status 定义退出码 1 为未登录。其他失败不泄露命令、邮箱或响应正文。
		if args[0] == "login" && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
			return nil, ErrCLISignedOut
		}
		return nil, ErrLSUnavailable
	}
	return out.buf.Bytes(), nil
}

func parseCLIQuota(data []byte) (LSQuotaSummary, error) {
	var response struct {
		Status  string
		Command struct {
			Name string
			Data struct {
				Groups []struct {
					Name, Description string
					Buckets           []struct {
						ID, Name, Description, Window string
						RemainingFraction             *float64 `json:"remaining_fraction"`
						ResetTime                     string   `json:"reset_time"`
						Disabled                      bool
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &response) != nil || response.Status != "SUCCESS" || response.Command.Name != "usage" {
		return LSQuotaSummary{}, ErrLSUnavailable
	}
	var summary LSQuotaSummary
	for _, group := range response.Command.Data.Groups {
		g := LSQuotaGroup{DisplayName: group.Name, Description: group.Description}
		for _, b := range group.Buckets {
			// CLI JSON 不是 LS 的 Proto3 载荷，不能把缺失的数值推断为零或按 reset 猜窗口。
			if b.Window != "5h" && b.Window != "weekly" || b.RemainingFraction == nil && !b.Disabled {
				continue
			}
			if b.RemainingFraction != nil && (*b.RemainingFraction < 0 || *b.RemainingFraction > 1) || b.ResetTime != "" && parseISONS(b.ResetTime) <= 0 {
				continue
			}
			g.Buckets = append(g.Buckets, LSQuotaBucket{
				BucketID: b.ID, DisplayName: b.Name, Description: b.Description, Window: b.Window,
				RemainingFraction: b.RemainingFraction, ResetTime: b.ResetTime, Disabled: b.Disabled,
			})
		}
		if len(g.Buckets) > 0 {
			summary.Groups = append(summary.Groups, g)
		}
	}
	if len(summary.Groups) == 0 {
		return LSQuotaSummary{}, ErrLSUnavailable
	}
	return summary, nil
}
