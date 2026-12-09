package cmd

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/SisyphusSQ/codex-pulse/server/config"
	gormv2 "github.com/SisyphusSQ/codex-pulse/server/internal/lib/gorm"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	schema_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/schema_repo"
	reporting_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/reporting_srv"
)

func restoreCodexArchiveCommand() *cobra.Command {
	var manifest, zone string
	var apply bool
	var timeout time.Duration
	command := &cobra.Command{Use: "restore-codex-archive", Short: "预览或恢复已确认被误排除的 Codex 归档用量", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if timeout <= 0 || timeout > 10*time.Minute {
			return fmt.Errorf("timeout must be positive and <= 10m")
		}
		location, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		file, err := os.Open(manifest)
		if err != nil {
			return err
		}
		defer file.Close()
		const manifestMax = 2 << 20
		body, err := io.ReadAll(io.LimitReader(file, manifestMax+1))
		if err != nil {
			return err
		}
		var targets []reporting_dto.ArchiveRecoveryTarget
		if len(body) > manifestMax || json.Unmarshal(body, &targets, json.RejectUnknownMembers(true)) != nil {
			return fmt.Errorf("invalid archive recovery manifest")
		}
		cfg, err := config.Load(configure)
		if err != nil {
			return err
		}
		cfg.ContextTimeout = timeout
		return withConfiguredDatabase(cmd.Context(), cfg, func(ctx context.Context, engine *gormv2.Engine) error {
			if err := schema_repo.NewSchema(engine).Check(ctx); err != nil {
				return err
			}
			service := reporting_srv.NewReporting(reporting_repo.NewReporting(engine))
			result, restoreErr := service.RecoverCodexArchive(ctx, targets, location, apply)
			encoded, err := json.Marshal(result, json.Deterministic(true))
			if err != nil {
				return errors.Join(restoreErr, err)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
			return errors.Join(restoreErr, err)
		})
	}}
	command.Flags().StringVar(&manifest, "manifest", "", "已核实的会话键、来源、revision 和摘要的私有 JSON 清单")
	command.Flags().StringVar(&zone, "time-zone", "Asia/Shanghai", "按此时区输出日对账")
	command.Flags().BoolVar(&apply, "apply", false, "提交恢复；默认仅预览")
	command.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "总执行期限（不超过 10m）")
	_ = command.MarkFlagRequired("manifest")
	return command
}
