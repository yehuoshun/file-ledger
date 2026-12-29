package registry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"file-ledger/internal/db"
	"file-ledger/internal/fsx"
)

// 路径巡检的 PostgreSQL 集成测试：只有设置了 FILE_LEDGER_TEST_DSN 才执行（本地默认跳过，
// CI 的 GitHub Actions 用 postgres service 提供真实数据库，验证 schema 迁移与 check_* 读写 SQL）。
// 依赖：建表脚本幂等；测试自己清理写入的行。
func setupPGStore(t *testing.T) (*Store, *pgx.Conn) {
	t.Helper()
	dsn := os.Getenv("FILE_LEDGER_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 FILE_LEDGER_TEST_DSN，跳过 PostgreSQL 集成测试")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("连接测试库失败: %v", err)
	}
	if err := db.EnsureSchema(ctx, conn); err != nil {
		t.Fatalf("初始化测试库表结构失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return NewStore(db.Wrap(conn)), conn
}

func TestCheckFieldsPG(t *testing.T) {
	store, conn := setupPGStore(t)
	ctx := context.Background()
	uniq := fmt.Sprintf("巡检-%d", time.Now().UnixNano())

	created, err := store.Create(ctx, &Entry{
		Alias: uniq, Paths: []Path{{Type: "local", Path: `D:\docs`}, {Type: "virtual", Path: "ali:docs"}},
	})
	if err != nil {
		t.Fatalf("创建条目失败: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DELETE FROM registry WHERE id=$1", created.ID)
	})
	if created.CheckStatus != "" || len(created.PathChecks) != 0 || created.CheckedAt != "" {
		t.Fatalf("新条目不应带巡检结果: %+v", created)
	}

	// 写回巡检结果并能从库里读回
	checkedAt := time.Now().UTC().Truncate(time.Second)
	checks := []PathCheck{
		{Type: "local", Path: `D:\docs`, Status: PathStatusMissing, Reason: "路径不存在"},
		{Type: "virtual", Path: "ali:docs", Status: PathStatusUnverified, Reason: ReasonVirtual},
	}
	updated, err := store.UpdateCheck(ctx, created.ID, CheckStatusMissing, checks, checkedAt)
	if err != nil {
		t.Fatalf("UpdateCheck 失败: %v", err)
	}
	if updated.CheckStatus != CheckStatusMissing || len(updated.PathChecks) != 2 || updated.CheckedAt != checkedAt.Format(time.RFC3339) {
		t.Fatalf("UpdateCheck 返回异常: %+v", updated)
	}
	got, err := store.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.CheckStatus != CheckStatusMissing || len(got.PathChecks) != 2 ||
		got.PathChecks[0].Reason != "路径不存在" || got.CheckedAt != checkedAt.Format(time.RFC3339) {
		t.Fatalf("读回巡检结果异常: %+v", got)
	}

	// 只改别名/描述：巡检结果保留
	got.Alias = uniq + "-改名"
	got.Note = "改备注"
	got.CheckStatus, got.PathChecks, got.CheckedAt = "", nil, "" // 模拟前端 PUT 不带只读字段
	samePaths, err := store.Update(ctx, created.ID, got)
	if err != nil {
		t.Fatalf("同路径 Update 失败: %v", err)
	}
	if samePaths.CheckStatus != CheckStatusMissing || len(samePaths.PathChecks) != 2 ||
		samePaths.CheckedAt != checkedAt.Format(time.RFC3339) {
		t.Fatalf("路径未变时巡检结果应保留: %+v", samePaths)
	}

	// 路径变化：巡检结果清空（旧结论不再可信）
	got.Paths = []Path{{Type: "local", Path: `E:\new-place`}}
	changed, err := store.Update(ctx, created.ID, got)
	if err != nil {
		t.Fatalf("改路径 Update 失败: %v", err)
	}
	if changed.CheckStatus != "" || len(changed.PathChecks) != 0 || changed.CheckedAt != "" {
		t.Fatalf("路径变化后巡检结果应清空: %+v", changed)
	}

	// 纯分类文件夹（无路径）不进巡检范围
	folder, err := store.Create(ctx, &Entry{Alias: uniq + "-文件夹", IsDir: true})
	if err != nil {
		t.Fatalf("创建文件夹失败: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DELETE FROM registry WHERE id=$1", folder.ID)
	})
	list, err := store.ListForCheck(ctx)
	if err != nil {
		t.Fatalf("ListForCheck 失败: %v", err)
	}
	hasCreated, hasFolder := false, false
	for _, e := range list {
		if e.ID == changed.ID {
			hasCreated = true
		}
		if e.ID == folder.ID {
			hasFolder = true
		}
	}
	if !hasCreated {
		t.Fatalf("带路径条目未出现在 ListForCheck 结果里")
	}
	if hasFolder {
		t.Fatalf("无路径文件夹不应出现在 ListForCheck 结果里")
	}

	// Get 找不到 / 非法 id 都映射 ErrNotFound
	if _, err := store.Get(ctx, "11111111-1111-4111-8111-111111111111"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get 不存在条目错误 = %v, 期望 ErrNotFound", err)
	}
	if _, err := store.Get(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get 非法 id 错误 = %v, 期望 ErrNotFound", err)
	}
}

func TestCheckerCheckEntryPG(t *testing.T) {
	store, conn := setupPGStore(t)
	ctx := context.Background()
	uniq := fmt.Sprintf("巡检写入-%d", time.Now().UnixNano())

	created, err := store.Create(ctx, &Entry{
		Alias: uniq, Paths: []Path{{Type: "local", Path: `D:\a`}, {Type: "local", Path: `D:\b`}},
	})
	if err != nil {
		t.Fatalf("创建条目失败: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DELETE FROM registry WHERE id=$1", created.ID)
	})

	c := NewChecker(store)
	c.stat = func(p string) error {
		if p == `D:\a` {
			return nil
		}
		return os.ErrNotExist
	}
	c.probeDrives = func(_ context.Context, drives []string) []fsx.DriveStatus {
		out := make([]fsx.DriveStatus, len(drives))
		for i, d := range drives {
			out[i] = fsx.DriveStatus{Drive: d, Online: true}
		}
		return out
	}
	updated, err := c.CheckEntry(ctx, created.ID)
	if err != nil {
		t.Fatalf("CheckEntry 失败: %v", err)
	}
	if updated.CheckStatus != CheckStatusPartial {
		t.Fatalf("CheckEntry 状态 = %q, 期望 partial", updated.CheckStatus)
	}
	got, err := store.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.CheckStatus != CheckStatusPartial || len(got.PathChecks) != 2 || got.CheckedAt == "" {
		t.Fatalf("CheckEntry 结果未持久化: %+v", got)
	}
}
