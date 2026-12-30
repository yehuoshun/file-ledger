package registry

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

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
