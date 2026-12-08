// Package audit 实现 audit 命令域：操作审计日志与安全审计日志。
package audit

import (
	"time"

	"github.com/huangxin8899/new-api-cli/errs"
	"github.com/huangxin8899/new-api-cli/internal/client"
	"github.com/huangxin8899/new-api-cli/internal/cmdutil"

	"github.com/spf13/cobra"
)

var defaultColumns = []string{"created_at", "username", "category", "action", "success", "status", "auth_method", "ip", "route"}

// NewCmd 构造 audit 命令树。
func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit <subcommand>",
		Short: "操作审计日志",
		Long: `查看操作审计日志。

` + "`list`" + ` 查全站审计记录，需要管理员；` + "`self`" + ` 只查自己的记录，任何已登录
用户都可用。审计类别（category）由服务端定义，非法值会被拒绝。`,
	}
	cmd.AddCommand(newListCmd(f, false), newListCmd(f, true))
	return cmd
}

// auditFilter 收拢审计查询的过滤条件。
type auditFilter struct {
	category        string
	tokenRef        string
	excludeTokenRef string
	requestID       string
	username        string
	success         string
	since           string
	start           string
	end             string
}

func (fl *auditFilter) register(cmd *cobra.Command, self bool) {
	s := cmd.Flags()
	s.StringVar(&fl.category, "category", "", "审计类别，如 access_token / channel / user")
	s.StringVar(&fl.tokenRef, "token-ref", "", "按访问令牌指纹过滤")
	s.StringVar(&fl.excludeTokenRef, "exclude-token-ref", "", "排除指定访问令牌指纹")
	s.StringVar(&fl.requestID, "request-id", "", "按请求 ID 过滤")
	s.StringVar(&fl.success, "success", "", "只看成功（true）或失败（false）")
	s.StringVar(&fl.since, "since", "", "最近多久，如 24h / 7d")
	s.StringVar(&fl.start, "start", "", "起始时间：Unix 秒或 2026-01-31 10:00:00")
	s.StringVar(&fl.end, "end", "", "结束时间，同上")
	if !self {
		s.StringVar(&fl.username, "username", "", "按用户名过滤")
	}
}

func (fl *auditFilter) query(cmd *cobra.Command) (*cmdutil.Query, error) {
	if fl.since != "" && fl.start != "" {
		return nil, errs.NewValidationError(errs.SubtypeInvalidArgument,
			"--since 与 --start 只能给一个").
			WithHint("相对区间用 --since 7d，绝对区间用 --start/--end").
			WithParams("--since", "--start")
	}
	q := cmdutil.NewQuery().
		Str("category", fl.category).
		Str("token_ref", fl.tokenRef).
		Str("exclude_token_ref", fl.excludeTokenRef).
		Str("request_id", fl.requestID).
		Str("username", fl.username)

	switch fl.success {
	case "":
	case "true", "false":
		q.Str("success", fl.success)
	default:
		return nil, errs.NewValidationError(errs.SubtypeInvalidArgument,
			"--success 只接受 true 或 false，收到 %q", fl.success).
			WithParams("--success")
	}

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
	return q, nil
}

func newListCmd(f *cmdutil.Factory, self bool) *cobra.Command {
	var lf cmdutil.ListFlags
	var filter auditFilter

	use, short, path := "list", "查询全站审计日志（需管理员）", "/api/audit"
	example := "  new-api-cli audit list --since 24h\n  new-api-cli audit list --category access_token --success false"
	if self {
		use, short, path = "self", "查询自己的审计日志", "/api/audit/self"
		example = "  new-api-cli audit self --since 7d\n  new-api-cli audit self --category security"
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
