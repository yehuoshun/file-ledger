package tag

import (
	"context"
	"fmt"
	"strings"

	"file-ledger/internal/logx"
	"file-ledger/internal/uuidx"
)

// Create 新增标签；name 必填且唯一；bg/fg 留空时按调色板分配（tag 表当前行数 % 4）
func (s *Store) Create(ctx context.Context, t *Tag) (*Tag, error) {
	name, err := NormalizeName(t.Name)
	if err != nil {
		return nil, err
	}
	t.Name = name
	t.BG = strings.TrimSpace(t.BG)
	t.FG = strings.TrimSpace(t.FG)
	if t.BG == "" || t.FG == "" {
		bg, fg, err := s.nextColors(ctx)
		if err != nil {
			return nil, err
		}
		if t.BG == "" {
			t.BG = bg
		}
		if t.FG == "" {
			t.FG = fg
		}
	}

	row := s.conn.QueryRow(ctx,
		`INSERT INTO tag (name, bg, fg) VALUES ($1, $2, $3) RETURNING `+tagCols,
		t.Name, t.BG, t.FG)
	created, err := scanTag(row)
	if err != nil {
		slog.Warn("create", "rid", logx.RIDFrom(ctx), "name", t.Name, "err", translateErr(err))
		return nil, translateErr(err)
	}
	slog.Info("create", "rid", logx.RIDFrom(ctx), "id", created.ID, "name", created.Name)
	return created, nil
}

// nextColors 按「tag 表当前行数 % 调色板长度」取一组配色
func (s *Store) nextColors(ctx context.Context) (string, string, error) {
	var n int
	if err := s.conn.QueryRow(ctx, "SELECT count(*) FROM tag").Scan(&n); err != nil {
		return "", "", fmt.Errorf("统计标签数失败: %w", err)
	}
	p := palette[n%len(palette)]
	return p[0], p[1], nil
}

// Update 部分更新：改名 / 改色 / 两者都改。
// name 为空 = 不改名（前端只改色时只传 bg/fg）；bg/fg 为空 = 沿用旧配色。
// 改名时同一事务把 registry.tags 里的旧名替换为新名。
func (s *Store) Update(ctx context.Context, id string, t *Tag) (*Tag, error) {
	if !uuidx.IsUUIDText(id) {
		return nil, ErrNotFound
	}
	// 名字可缺省（部分更新），给了就必须合法
	name := strings.TrimSpace(t.Name)
	if name != "" {
		var err error
		if name, err = NormalizeName(name); err != nil {
			return nil, err
		}
	}
	t.Name = name
	t.BG = strings.TrimSpace(t.BG)
	t.FG = strings.TrimSpace(t.FG)

	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 先取旧名与旧配色：改名要同步 registry.tags，空字段沿用旧值
	var oldName, oldBG, oldFG string
	if err := tx.QueryRow(ctx,
		"SELECT name, bg, fg FROM tag WHERE id = $1", id).Scan(&oldName, &oldBG, &oldFG); err != nil {
		return nil, translateErr(err)
	}
	if t.Name == "" {
		t.Name = oldName
	}
	if t.BG == "" {
		t.BG = oldBG
	}
	if t.FG == "" {
		t.FG = oldFG
	}

	row := tx.QueryRow(ctx,
		`UPDATE tag SET name = $1, bg = $2, fg = $3 WHERE id = $4 RETURNING `+tagCols,
		t.Name, t.BG, t.FG, id)
	updated, err := scanTag(row)
	if err != nil {
		slog.Warn("update", "rid", logx.RIDFrom(ctx), "id", id, "err", translateErr(err))
		return nil, translateErr(err)
	}

	// 改名：同一事务里把条目上的旧标签名换成新名
	if oldName != t.Name {
		if _, err := tx.Exec(ctx, sqlRenameTagInRegistry, oldName, t.Name); err != nil {
			return nil, fmt.Errorf("同步条目标签失败: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("提交事务失败: %w", err)
	}
	slog.Info("update", "rid", logx.RIDFrom(ctx), "id", updated.ID,
		"name", updated.Name, "old", oldName)
	return updated, nil
}

// Delete 删除标签；同一事务里把该名字从所有 registry.tags 中剔除；不存在返回 ErrNotFound
func (s *Store) Delete(ctx context.Context, id string) error {
	if !uuidx.IsUUIDText(id) {
		return ErrNotFound
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var name string
	if err := tx.QueryRow(ctx, "SELECT name FROM tag WHERE id = $1", id).Scan(&name); err != nil {
		return translateErr(err)
	}
	res, err := tx.Exec(ctx, "DELETE FROM tag WHERE id = $1", id)
	if err != nil {
		return fmt.Errorf("删除标签失败: %w", err)
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	// 同一事务：把该名字从所有条目的 tags 里剔除
	if _, err := tx.Exec(ctx, sqlRemoveTagFromRegistry, name); err != nil {
		return fmt.Errorf("摘除条目标签失败: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}
	slog.Info("delete", "rid", logx.RIDFrom(ctx), "id", id, "name", name)
	return nil
}
