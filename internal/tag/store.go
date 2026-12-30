package tag

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"file-ledger/internal/db"
	"file-ledger/internal/logx"
)

var slog = logx.New("tag")

// Store 标签字典存储：并发安全的连接包装（pgx.Conn 本身不支持并发，见 internal/db/conn.go）
type Store struct {
	conn *db.Conn
}

// NewStore 创建标签存储
func NewStore(conn *db.Conn) *Store {
	return &Store{conn: conn}
}

const tagCols = "id, name, bg, fg, created_at"

// sqlRenameTagInRegistry 把 registry.tags 数组里的 $1 替换为 $2（纯 jsonb 数组操作，不把整行读进内存）
const sqlRenameTagInRegistry = `
UPDATE registry r
SET tags = (
    SELECT COALESCE(
               jsonb_agg(CASE WHEN elem = to_jsonb($1::text) THEN to_jsonb($2::text) ELSE elem END
                         ORDER BY ord),
               '[]'::jsonb)
    FROM jsonb_array_elements(r.tags) WITH ORDINALITY AS t(elem, ord)
)
WHERE r.tags @> jsonb_build_array($1::text)`

// sqlRemoveTagFromRegistry 把 $1 从 registry.tags 数组里剔除（纯 jsonb 数组操作）
const sqlRemoveTagFromRegistry = `
UPDATE registry r
SET tags = (
    SELECT COALESCE(jsonb_agg(elem ORDER BY ord), '[]'::jsonb)
    FROM jsonb_array_elements(r.tags) WITH ORDINALITY AS t(elem, ord)
    WHERE elem <> to_jsonb($1::text)
)
WHERE r.tags @> jsonb_build_array($1::text)`

// scanTag 把查询行扫成 Tag
func scanTag(row pgx.Row) (*Tag, error) {
	var (
		t         Tag
		createdAt time.Time
	)
	if err := row.Scan(&t.ID, &t.Name, &t.BG, &t.FG, &createdAt); err != nil {
		return nil, err
	}
	// timestamptz 二进制协议必须扫进 time.Time，再转字符串输出
	t.CreatedAt = createdAt.Format(time.RFC3339)
	return &t, nil
}

// List 标签全量，按 name 升序
func (s *Store) List(ctx context.Context) ([]Tag, error) {
	rows, err := s.conn.Query(ctx, "SELECT "+tagCols+" FROM tag ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("查询标签失败: %w", err)
	}
	defer rows.Close()

	out := make([]Tag, 0)
	for rows.Next() {
		t, err := scanTag(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描标签失败: %w", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// likeEscaper 转义 LIKE/ILIKE 通配符（PG 默认转义符是反斜杠），让用户输入的百分号/下划线/反斜杠按字面匹配
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike 把搜索词里的 LIKE 通配符转义成字面量
func escapeLike(q string) string { return likeEscaper.Replace(q) }

// ListPaged 按名字包含匹配（大小写不敏感）分页查询标签，返回当页数据与匹配总数。
// q 为空表示不过滤（LIKE 模式退化为 "%%"，命中全部）；排序按 name 升序，与 List 一致。
// limit/offset 的合法性由 api 层校验。
func (s *Store) ListPaged(ctx context.Context, q string, limit, offset int) ([]Tag, int, error) {
	pattern := escapeLike(q)
	var total int
	if err := s.conn.QueryRow(ctx,
		"SELECT count(*) FROM tag WHERE name ILIKE '%'||$1||'%'", pattern).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计标签数失败: %w", err)
	}

	rows, err := s.conn.Query(ctx,
		"SELECT "+tagCols+" FROM tag WHERE name ILIKE '%'||$1||'%' ORDER BY name LIMIT $2 OFFSET $3",
		pattern, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("查询标签失败: %w", err)
	}
	defer rows.Close()

	out := make([]Tag, 0)
	for rows.Next() {
		t, err := scanTag(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("扫描标签失败: %w", err)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// ListByNames 按名字批量精确取标签（名单由 api 层 trim 去空）；名字不存在直接忽略，
// 排序按 name 升序。返回条数即命中数。
func (s *Store) ListByNames(ctx context.Context, names []string) ([]Tag, error) {
	out := make([]Tag, 0, len(names))
	if len(names) == 0 {
		return out, nil
	}

	rows, err := s.conn.Query(ctx,
		"SELECT "+tagCols+" FROM tag WHERE name = ANY($1) ORDER BY name", names)
	if err != nil {
		return nil, fmt.Errorf("查询标签失败: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		t, err := scanTag(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描标签失败: %w", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// translateErr 把 pgx 错误映射为业务错误：
// 唯一约束冲突(23505) → ErrNameTaken；无行 → ErrNotFound
func translateErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrNameTaken
	}
	return err
}
