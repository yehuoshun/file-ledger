package tag

import (
	"context"
	"fmt"
	"strings"

	"file-ledger/internal/logx"
)

// Ensure 批量登记缺失标签：trim、丢空、按首次出现去重、超长截断到 MaxNameRunes；
// 缺失的按调色板顺序（从 tag 表当前行数起）分配配色，ON CONFLICT DO NOTHING 保证幂等。
func (s *Store) Ensure(ctx context.Context, names []string) error {
	cleaned := normalizeNames(names)
	if len(cleaned) == 0 {
		return nil
	}

	// 已存在的名字一次查出，避免逐个 round trip
	rows, err := s.conn.Query(ctx, "SELECT name FROM tag WHERE name = ANY($1)", cleaned)
	if err != nil {
		return fmt.Errorf("查询已存在标签失败: %w", err)
	}
	existing := make(map[string]struct{}, len(cleaned))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("扫描标签名失败: %w", err)
		}
		existing[name] = struct{}{}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("读取标签名失败: %w", err)
	}

	missing := make([]string, 0, len(cleaned))
	for _, name := range cleaned {
		if _, ok := existing[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	var n int
	if err := s.conn.QueryRow(ctx, "SELECT count(*) FROM tag").Scan(&n); err != nil {
		return fmt.Errorf("统计标签数失败: %w", err)
	}
	bgs := make([]string, len(missing))
	fgs := make([]string, len(missing))
	for i := range missing {
		p := palette[(n+i)%len(palette)]
		bgs[i], fgs[i] = p[0], p[1]
	}

	res, err := s.conn.Exec(ctx,
		`INSERT INTO tag (name, bg, fg)
		 SELECT * FROM unnest($1::text[], $2::text[], $3::text[])
		 ON CONFLICT (name) DO NOTHING`,
		missing, bgs, fgs)
	if err != nil {
		return fmt.Errorf("登记标签失败: %w", err)
	}
	slog.Info("ensure", "rid", logx.RIDFrom(ctx),
		"requested", len(cleaned), "added", res.RowsAffected())
	return nil
}

// normalizeNames trim、丢空、按首次出现去重、超长截断（批量登记用，不因脏数据中断保存）
func normalizeNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		name = TruncateName(name)
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}
