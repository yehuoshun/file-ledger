package registry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"file-ledger/internal/fsx"
)

// 路径巡检（解决「台账与现实漂移」）：只读 os.Stat 核对每条 local/mount 路径是否存在，
// virtual 路径标为 unverified；结果持久化到 registry.check_status / path_checks / checked_at。
// 只标记、不自动删除、不改动任何文件。

// errStatTimeout 单条路径探测超时（掉线的网络路径可能长时间阻塞），按离线处理
var errStatTimeout = errors.New("探测超时")

// CheckStore 巡检需要的存储能力（接口便于单测替身）
type CheckStore interface {
	ListForCheck(ctx context.Context) ([]Entry, error)
	Get(ctx context.Context, id string) (*Entry, error)
	UpdateCheck(ctx context.Context, id, status string, checks []PathCheck, checkedAt time.Time) (*Entry, error)
}

// Checker 台账路径巡检器
type Checker struct {
	store CheckStore
	// stat 可注入的路径存在性探测（仅测试用；nil = os.Stat）
	stat func(string) error
	// probeDrives 可注入的盘符探测（仅测试用；nil = fsx.ProbeDrives）
	probeDrives func(context.Context, []string) []fsx.DriveStatus
}

// NewChecker 创建巡检器
func NewChecker(store CheckStore) *Checker {
	return &Checker{store: store}
}

// probe 探测盘符在线状态
func (c *Checker) probe(ctx context.Context, drives []string) []fsx.DriveStatus {
	if c.probeDrives != nil {
		return c.probeDrives(ctx, drives)
	}
	return fsx.ProbeDrives(ctx, drives)
}

// ListForCheck 取出所有带路径的条目（巡检范围）；按别名排序，结果稳定
func (s *Store) ListForCheck(ctx context.Context) ([]Entry, error) {
	rows, err := s.conn.Query(ctx,
		"SELECT "+entryCols+" FROM registry WHERE jsonb_typeof(paths) = 'array' AND jsonb_array_length(paths) > 0 ORDER BY alias, id")
	if err != nil {
		return nil, fmt.Errorf("查询待巡检条目失败: %w", err)
	}
	defer rows.Close()

	out := make([]Entry, 0)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描待巡检条目失败: %w", err)
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// Get 按 id 取单条台账；不存在（含非法 UUID）返回 ErrNotFound
func (s *Store) Get(ctx context.Context, id string) (*Entry, error) {
	if !IsUUIDText(id) {
		return nil, ErrNotFound
	}
	row := s.conn.QueryRow(ctx, "SELECT "+entryCols+" FROM registry WHERE id=$1", id)
	e, err := scanEntry(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("查询条目失败: %w", err)
	}
	return e, nil
}

// UpdateCheck 写回单个条目的巡检结果；不修改 alias/paths 等用户字段。
// 注意：updated_at 触发器会把巡检也算一次更新（个人工具可接受，未单独绕开）。
func (s *Store) UpdateCheck(ctx context.Context, id, status string, checks []PathCheck, checkedAt time.Time) (*Entry, error) {
	if !IsUUIDText(id) {
		return nil, ErrNotFound
	}
	if checks == nil {
		checks = []PathCheck{}
	}
	raw, err := marshalJSONB(checks)
	if err != nil {
		return nil, err
	}
	row := s.conn.QueryRow(ctx,
		`UPDATE registry SET check_status=$1, path_checks=$2, checked_at=$3
		 WHERE id=$4 RETURNING `+entryCols,
		status, raw, checkedAt, id)
	updated, err := scanEntry(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("保存巡检结果失败: %w", err)
	}
	return updated, nil
}

// CheckAll 巡检所有带路径的条目并持久化结果，返回条数汇总。
// 盘符先探测一次（离线盘不必逐路径等超时）；条目之间最多 8 路并发做 os.Stat，落库串行。
func (c *Checker) CheckAll(ctx context.Context) (CheckSummary, error) {
	entries, err := c.store.ListForCheck(ctx)
	if err != nil {
		return CheckSummary{}, err
	}

	checkedAt := time.Now().UTC().Truncate(time.Second)
	summary := CheckSummary{CheckedAt: checkedAt.Format(time.RFC3339)}

	drives := collectDrives(entries)
	driveStatuses := map[string]fsx.DriveStatus{}
	for _, st := range c.probe(ctx, drives) {
		driveStatuses[st.Drive] = st
	}

	type result struct {
		entry  Entry
		checks []PathCheck
		status string
	}
	results := make([]result, len(entries))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range entries {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			checks := evaluatePaths(entries[i].Paths, driveStatuses, c.statPath(ctx))
			results[i] = result{entry: entries[i], checks: checks, status: aggregateChecks(checks)}
		}(i)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return CheckSummary{}, err
	}

	for _, r := range results {
		if _, err := c.store.UpdateCheck(ctx, r.entry.ID, r.status, r.checks, checkedAt); err != nil {
			return summary, err
		}
		summary.Checked++
		switch r.status {
		case CheckStatusOK:
			summary.OK++
		case CheckStatusPartial:
			summary.Partial++
		case CheckStatusMissing:
			summary.Missing++
		case CheckStatusOffline:
			summary.Offline++
		case CheckStatusUnverified:
			summary.Unverified++
		}
	}
	return summary, nil
}

// CheckEntry 巡检单个条目并持久化；没有路径的条目（纯分类文件夹）原样返回、不写库。
func (c *Checker) CheckEntry(ctx context.Context, id string) (*Entry, error) {
	e, err := c.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(e.Paths) == 0 {
		return e, nil
	}

	drives := map[string]struct{}{}
	for _, p := range e.Paths {
		if d := driveOfPath(p.Path); d != "" && p.Type != "virtual" {
			drives[d] = struct{}{}
		}
	}
	driveStatuses := map[string]fsx.DriveStatus{}
	if len(drives) > 0 {
		list := make([]string, 0, len(drives))
		for d := range drives {
			list = append(list, d)
		}
		for _, st := range c.probe(ctx, list) {
			driveStatuses[st.Drive] = st
		}
	}

	checks := evaluatePaths(e.Paths, driveStatuses, c.statPath(ctx))
	status := aggregateChecks(checks)
	checkedAt := time.Now().UTC().Truncate(time.Second)
	updated, err := c.store.UpdateCheck(ctx, e.ID, status, checks, checkedAt)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// statPath 返回带单路径超时的探测函数（掉线路径最多等 fsx.ProbeTimeout）
func (c *Checker) statPath(ctx context.Context) func(string) error {
	fn := c.stat
	if fn == nil {
		fn = func(p string) error {
			_, err := os.Stat(p)
			return err
		}
	}
	return func(p string) error {
		done := make(chan error, 1)
		go func() { done <- fn(p) }()
		timer := time.NewTimer(fsx.ProbeTimeout)
		defer timer.Stop()
		select {
		case err := <-done:
			return err
		case <-timer.C:
			return errStatTimeout
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// collectDrives 收集一批条目里出现的全部盘符（"D:" 归一，去重）
func collectDrives(entries []Entry) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0)
	for _, e := range entries {
		for _, p := range e.Paths {
			if p.Type == "virtual" {
				continue
			}
			d := driveOfPath(p.Path)
			if d == "" {
				continue
			}
			if _, ok := seen[d]; ok {
				continue
			}
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	return out
}

// driveOfPath 取 Windows 盘符绝对路径的盘符（"D:\\x" → "D:"）；非盘符路径返回空串
func driveOfPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return strings.ToUpper(p[:1]) + ":"
	}
	return ""
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// evaluatePaths 计算一组路径的巡检结果；drives 是盘符在线状态，stat 是路径存在性探测
func evaluatePaths(paths []Path, drives map[string]fsx.DriveStatus, stat func(string) error) []PathCheck {
	out := make([]PathCheck, len(paths))
	var wg sync.WaitGroup
	for i, p := range paths {
		wg.Add(1)
		go func(i int, p Path) {
			defer wg.Done()
			pc := PathCheck{Type: p.Type, Path: p.Path}
			if p.Type == "virtual" {
				pc.Status = PathStatusUnverified
				pc.Reason = ReasonVirtual
				out[i] = pc
				return
			}
			if d := driveOfPath(p.Path); d != "" {
				if st, ok := drives[d]; ok && !st.Online {
					pc.Status = PathStatusOffline
					pc.Reason = st.Reason
					if pc.Reason == "" {
						pc.Reason = fsx.ReasonOffline
					}
					out[i] = pc
					return
				}
			}
			pc.Status, pc.Reason = classifyStatError(stat(p.Path))
			out[i] = pc
		}(i, p)
	}
	wg.Wait()
	return out
}

// classifyStatError 把 os.Stat 错误归为路径巡检状态
func classifyStatError(err error) (status, reason string) {
	switch {
	case err == nil:
		return PathStatusOK, ""
	case errors.Is(err, errStatTimeout):
		return PathStatusOffline, fsx.ReasonTimeout
	case errors.Is(err, os.ErrNotExist):
		return PathStatusMissing, "路径不存在"
	case errors.Is(err, os.ErrPermission):
		return PathStatusError, "无权限访问"
	default:
		return PathStatusError, "无法访问: " + err.Error()
	}
}

// aggregateChecks 由单路径结果汇总条目状态：忽略虚拟路径的 unverified；
// 全部可核对路径存在=ok；部分存在=partial；全离线=offline；其余（缺失/异常）=missing。
func aggregateChecks(checks []PathCheck) string {
	if len(checks) == 0 {
		return ""
	}
	var ok, offline, verifiable int
	for _, c := range checks {
		switch c.Status {
		case PathStatusOK:
			ok++
			verifiable++
		case PathStatusOffline:
			offline++
			verifiable++
		case PathStatusMissing, PathStatusError:
			verifiable++
		case PathStatusUnverified:
			// 虚拟路径不参与判定
		}
	}
	if verifiable == 0 {
		return CheckStatusUnverified
	}
	if ok == verifiable {
		return CheckStatusOK
	}
	if ok > 0 {
		return CheckStatusPartial
	}
	if offline == verifiable {
		return CheckStatusOffline
	}
	return CheckStatusMissing
}
