// Package log 实现 log 命令域：调用日志查询与用量统计。
package log

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/huangxin8899/new-api-cli/errs"
	"github.com/huangxin8899/new-api-cli/internal/client"
	"github.com/huangxin8899/new-api-cli/internal/cmdutil"

	"github.com/spf13/cobra"
)

// 日志类型取值来自 New API 的 model.LogType* 常量。
var logTypes = map[string]int{
	"all":     0,
	"topup":   1,
	"consume": 2,
	"manage":  3,
	"system":  4,
	"error":   5,
	"refund":  6,
	"login":   7,
}

var defaultColumns = []string{"created_at", "username", "token_name", "model_name", "quota", "prompt_tokens", "completion_tokens", "use_time", "channel_id"}

// NewCmd 构造 log 命令树。
func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log <subcommand>",
		Short: "调用日志与用量统计",
		Long: `查询调用日志。

` + "`list`" + ` / ` + "`stat`" + ` 查全站数据，需要管理员；` + "`self`" + ` / ` + "`self-stat`" + `
查当前用户自己的数据，普通用户即可。`,
	}
	cmd.AddCommand(
		newListCmd(f, false),
		newListCmd(f, true),
		newStatCmd(f, false),
		newStatCmd(f, true),
		newExportCmd(f, false),
		newExportCmd(f, true),
	)
	return cmd
}

// logFilter 收拢日志查询的过滤条件。self 与全站两条路径共用同一组 flag，
// 只是 self 路径不接受 --username / --channel。
type logFilter struct {
	logType    string
	since      string
	start      string
	end        string
	username   string
	tokenName  string
	modelName  string
	group      string
	channel    int
	requestID  string
	upstreamID string
}

func (fl *logFilter) register(cmd *cobra.Command, self bool) {
	s := cmd.Flags()
	s.StringVar(&fl.logType, "type", "all", "日志类型：all|topup|consume|manage|system|error|refund|login")
	s.StringVar(&fl.since, "since", "", "最近多久，如 24h / 7d（与 --start 互斥）")
	s.StringVar(&fl.start, "start", "", "起始时间：Unix 秒或 2026-01-31 10:00:00")
	s.StringVar(&fl.end, "end", "", "结束时间，同上")
	s.StringVar(&fl.tokenName, "token-name", "", "按令牌名过滤")
	s.StringVar(&fl.modelName, "model", "", "按模型名过滤")
	s.StringVar(&fl.group, "group", "", "按分组过滤")
	s.StringVar(&fl.requestID, "request-id", "", "按请求 ID 精确查找")
	s.StringVar(&fl.upstreamID, "upstream-request-id", "", "按上游请求 ID 查找")
	if !self {
		s.StringVar(&fl.username, "username", "", "按用户名过滤")
		s.IntVar(&fl.channel, "channel", 0, "按渠道 ID 过滤")
	}
}

// query 把过滤条件编成查询参数。--since 与 --start 互斥，避免出现
// 两个都给却只有一个生效的静默歧义。
func (fl *logFilter) query(cmd *cobra.Command) (*cmdutil.Query, error) {
	q := cmdutil.NewQuery()

	if fl.since != "" && fl.start != "" {
		return nil, errs.NewValidationError(errs.SubtypeInvalidArgument,
			"--since 与 --start 只能给一个").
			WithHint("相对区间用 --since 7d，绝对区间用 --start/--end").
			WithParams("--since", "--start")
	}

	t, err := cmdutil.ParseEnumInt(fl.logType, "--type", logTypes)
	if err != nil {
		return nil, err
	}
	// 0 是"不按类型过滤"，Int 会跳过零值，正好符合语义。
	q.Int("type", t)

	switch {
	case fl.since != "":
		ts, err := cmdutil.ParseRelativeSince(fl.since, "--since", time.Now())
		if err != nil {
			return nil, err
		}
		q.Int64("start_timestamp", ts)
	case fl.start != "":
		ts, err := cmdutil.ParseTimestamp(fl.start, "--start")
		if err != nil {
			return nil, err
		}
		q.Int64("start_timestamp", ts)
	}
	if fl.end != "" {
		ts, err := cmdutil.ParseTimestamp(fl.end, "--end")
		if err != nil {
			return nil, err
		}
		q.Int64("end_timestamp", ts)
	}

	q.Str("username", fl.username).
		Str("token_name", fl.tokenName).
		Str("model_name", fl.modelName).
		Str("group", fl.group).
		Str("request_id", fl.requestID).
		Str("upstream_request_id", fl.upstreamID).
		Int("channel", fl.channel)
	return q, nil
}

func newListCmd(f *cmdutil.Factory, self bool) *cobra.Command {
	var lf cmdutil.ListFlags
	var filter logFilter

	use, short, path := "list", "查询全站调用日志（需管理员）", "/api/log/"
	example := "  new-api-cli log list --since 24h\n  new-api-cli log list --model gpt-4o --format table"
	if self {
		use, short, path = "self", "查询自己的调用日志", "/api/log/self"
		example = "  new-api-cli log self --since 7d\n  new-api-cli log self --request-id abc123"
	}

	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Args:    cobra.NoArgs,
		Example: example,
		RunE: func(cmd *cobra.Command, _ []string) error {
			q, err := filter.query(cmd)
			if err != nil {
				return err
			}
			return f.RunList(cmdutil.Context(cmd), client.Request{
				Method: "GET",
				Path:   path,
				Query:  q.Values(),
			}, &lf, defaultColumns)
		},
	}
	lf.Register(cmd)
	filter.register(cmd, self)
	cmdutil.SetRisk(cmd, cmdutil.RiskRead)
	return cmd
}

// newExportCmd 把匹配的日志导出为 NDJSON。服务端流式返回，每条日志一行，
// 最后一行是结果信封（含 count）；这里把它剥掉，只保留干净的数据行。
func newExportCmd(f *cmdutil.Factory, self bool) *cobra.Command {
	var filter logFilter
	var output string
	use, short, path := "export", "导出全站日志为 NDJSON（需管理员）", "/api/log/export"
	if self {
		use, short, path = "self-export", "导出自己的日志为 NDJSON", "/api/log/self/export"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: `按过滤条件导出日志，每行一条 JSON（NDJSON）。

服务端会限制可导出的时间跨度，且同一用户同时只能有一个导出任务。
默认写到 stdout；用 --output <file> 写入文件。导出不受 --format 影响。

` + "`self-export`" + ` 需要站点开启用户日志导出。`,
		Args:    cobra.NoArgs,
		Example: "  new-api-cli log export --since 24h > logs.ndjson\n  new-api-cli log export --type error --since 7d --output errors.ndjson",
		RunE: func(cmd *cobra.Command, _ []string) error {
			q, err := filter.query(cmd)
			if err != nil {
				return err
			}
			req := client.Request{Method: "GET", Path: path, Query: q.Values()}
			if f.Globals.DryRun {
				return f.DryRunResult(req)
			}
			settings, err := f.Settings()
			if err != nil {
				return err
			}
			if err := settings.RequireToken(); err != nil {
				return err
			}
			c, err := f.Client()
			if err != nil {
				return err
			}
			resp, err := c.DoRaw(cmdutil.Context(cmd), req)
			if err != nil {
				return err
			}
			if resp.HTTPStatus >= 400 {
				return errs.NewAPIError("", "导出失败（HTTP %d）：%s", resp.HTTPStatus, firstLine(resp.Body)).
					WithHint("确认当前账号有日志导出权限，且时间跨度未超过站点上限")
			}
			body, count, err := stripExportFooter(resp.Body)
			if err != nil {
				return err
			}

			dest := cmd.OutOrStdout()
			var file *os.File
			if output != "" && output != "-" {
				file, err = os.Create(output)
				if err != nil {
					return errs.NewValidationError(errs.SubtypeFileIO,
						"创建导出文件失败: %v", err).WithParams("--output")
				}
				defer file.Close()
				dest = file
			}
			if _, err := dest.Write(body); err != nil {
				return errs.NewInternalError("写入导出结果失败: %v", err)
			}
			if file != nil {
				e, err := f.Emitter()
				if err == nil {
					e.Info("已导出 %d 条日志到 %s", count, output)
				}
			}
			return nil
		},
	}
	filter.register(cmd, self)
	cmd.Flags().StringVarP(&output, "output", "o", "-", "输出文件路径，- 表示 stdout")
	cmdutil.SetRisk(cmd, cmdutil.RiskRead)
	return cmd
}

// stripExportFooter 剥掉服务端在流末尾追加的 {"success":...} 结果行。
func stripExportFooter(body []byte) ([]byte, int, error) {
	trimmed := bytes.TrimRight(body, "\r\n")
	if len(trimmed) == 0 {
		return body, 0, nil
	}
	idx := bytes.LastIndexByte(trimmed, '\n')
	last := trimmed
	if idx >= 0 {
		last = trimmed[idx+1:]
	}
	var env struct {
		Success *bool  `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(last), &env); err != nil || env.Success == nil {
		return body, 0, nil
	}
	out := []byte(nil)
	if idx >= 0 {
		out = bytes.TrimRight(trimmed[:idx], "\r\n")
		if len(out) > 0 {
			out = append(out, '\n')
		}
	}
	if !*env.Success {
		return out, 0, errs.NewAPIError("", "导出中断：%s", env.Message)
	}
	return out, env.Data.Count, nil
}

func firstLine(body []byte) string {
	line := string(body)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	if len(line) > 200 {
		line = line[:200] + "…"
	}
	return line
}

func newStatCmd(f *cmdutil.Factory, self bool) *cobra.Command {
	var filter logFilter

	use, short, path := "stat", "统计全站消耗额度与 RPM/TPM（需管理员）", "/api/log/stat"
	if self {
		use, short, path = "self-stat", "统计自己的消耗额度与 RPM/TPM", "/api/log/self/stat"
	}

	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Args:    cobra.NoArgs,
		Example: "  new-api-cli log " + use + " --since 24h",
		RunE: func(cmd *cobra.Command, _ []string) error {
			q, err := filter.query(cmd)
			if err != nil {
				return err
			}
			return f.RunSingle(cmdutil.Context(cmd), client.Request{
				Method: "GET",
				Path:   path,
				Query:  q.Values(),
			}, cmdutil.WithColumns("quota", "rpm", "tpm"))
		},
	}
	filter.register(cmd, self)
	cmdutil.SetRisk(cmd, cmdutil.RiskRead)
	return cmd
}
