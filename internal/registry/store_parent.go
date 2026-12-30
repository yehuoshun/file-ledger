package registry

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// checkParent 父条目存在性校验（parentId 为空=顶层，跳过）；不存在返回 ErrParentNotFound
func (s *Store) checkParent(ctx context.Context, parentID *string) error {
	if parentID == nil || *parentID == "" {
		return nil
	}
	if !IsUUIDText(*parentID) {
		return ErrParentNotFound
	}
	var exists bool
	if err := s.conn.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM registry WHERE id = $1)", *parentID).Scan(&exists); err != nil {
		return fmt.Errorf("校验父条目失败: %w", err)
	}
	if !exists {
		return ErrParentNotFound
	}
	return nil
}

// checkParentCycle 成环校验：新父级不能是自己，也不能是自己的子孙（parentId 为空=顶层，跳过）。
// 用递归 CTE 从新父级向上追溯祖先链，途中遇到 id 即成环；深度上限兜住脏数据里已有的环。
func (s *Store) checkParentCycle(ctx context.Context, id string, parentID *string) error {
	if parentID == nil || *parentID == "" {
		return nil
	}
	if *parentID == id {
		return ErrParentCycle
	}
	var cycle bool
	if err := s.conn.QueryRow(ctx, `
		WITH RECURSIVE ancestors(id, parent_id, depth) AS (
			SELECT id, parent_id, 1 FROM registry WHERE id = $1
			UNION ALL
			SELECT r.id, r.parent_id, a.depth + 1
			FROM registry r JOIN ancestors a ON r.id = a.parent_id
			WHERE a.depth < 1000
		)
		SELECT EXISTS (SELECT 1 FROM ancestors WHERE id = $2)`, *parentID, id).Scan(&cycle); err != nil {
		return fmt.Errorf("校验父级层级失败: %w", err)
	}
	if cycle {
		return ErrParentCycle
	}
	return nil
}

// translateErr 把 pgx 错误映射为业务错误：
// 唯一约束冲突(23505) → ErrAliasTaken；无行 → ErrNotFound
func translateErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrAliasTaken
	}
	return err
}
