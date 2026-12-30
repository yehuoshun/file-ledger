package test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"net/http"
	"net/url"
)

func TestTagListShape(t *testing.T) {
	store := newMockTagStore()
	mustCreateTags(t, store, "工作")
	ts := setupTags(t, store)

	page := getTagList(t, ts, "", http.StatusOK)
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("total = %d, items = %d, 期望各 1", page.Total, len(page.Items))
	}
	for _, key := range []string{"id", "name", "bg", "fg", "createdAt"} {
		if _, ok := page.Items[0][key]; !ok {
			t.Fatalf("返回缺少字段 %q: %v", key, page.Items[0])
		}
	}
	if page.Items[0]["name"] != "工作" {
		t.Fatalf("name = %v, 期望 工作", page.Items[0]["name"])
	}
}

// TestTagListPaged limit/offset 分页，total 始终是匹配总数，越界返回空数组
func TestTagListPaged(t *testing.T) {
	store := newMockTagStore()
	mustCreateTags(t, store, "a5", "a3", "a1", "a4", "a2")
	ts := setupTags(t, store)

	// 不给参数：默认 limit=50，一次拿全
	page := getTagList(t, ts, "", http.StatusOK)
	if page.Total != 5 || !slices.Equal(page.names(), []string{"a1", "a2", "a3", "a4", "a5"}) {
		t.Fatalf("默认分页 = total %d %v, 期望 total 5 按 name 升序", page.Total, page.names())
	}

	// 第二页：offset=2&limit=2 → 第 3、4 条
	page = getTagList(t, ts, "?limit=2&offset=2", http.StatusOK)
	if page.Total != 5 || !slices.Equal(page.names(), []string{"a3", "a4"}) {
		t.Fatalf("分页 = total %d %v, 期望 total 5 [a3 a4]", page.Total, page.names())
	}

	// 尾页不足一页
	page = getTagList(t, ts, "?limit=2&offset=4", http.StatusOK)
	if page.Total != 5 || !slices.Equal(page.names(), []string{"a5"}) {
		t.Fatalf("尾页 = total %d %v, 期望 total 5 [a5]", page.Total, page.names())
	}

	// 越界：items 是 [] 而不是 null（前端直接 for 循环）
	page = getTagList(t, ts, "?limit=2&offset=10", http.StatusOK)
	if page.Total != 5 || len(page.Items) != 0 {
		t.Fatalf("越界分页 = total %d, items %d, 期望 5 / 0", page.Total, len(page.Items))
	}
	if !strings.Contains(page.raw, `"items":[]`) {
		t.Fatalf("越界分页 items 应为空数组，实际 %s", page.raw)
	}

	// limit/offset 传空串 = 走默认值
	page = getTagList(t, ts, "?limit=&offset=", http.StatusOK)
	if page.Total != 5 || len(page.Items) != 5 {
		t.Fatalf("空参数 = total %d, items %d, 期望 5 / 5", page.Total, len(page.Items))
	}
}

// TestTagListSearch q 名字包含匹配、大小写不敏感、% 与 _ 按字面匹配
func TestTagListSearch(t *testing.T) {
	store := newMockTagStore()
	mustCreateTags(t, store, "工作", "工作台", "BACKUP", "100%进度", "a_b", "axb")
	ts := setupTags(t, store)

	// 大小写不敏感
	page := getTagList(t, ts, "?q=backup", http.StatusOK)
	if page.Total != 1 || !slices.Equal(page.names(), []string{"BACKUP"}) {
		t.Fatalf("q=backup = total %d %v, 期望 total 1 [BACKUP]", page.Total, page.names())
	}

	// 名字包含匹配（不是前缀）
	page = getTagList(t, ts, "?q="+url.QueryEscape("工作"), http.StatusOK)
	if page.Total != 2 || !slices.Equal(page.names(), []string{"工作", "工作台"}) {
		t.Fatalf("q=工作 = total %d %v, 期望 total 2 [工作 工作台]", page.Total, page.names())
	}

	// % 当字面量，不是通配符
	page = getTagList(t, ts, "?q="+url.QueryEscape("%"), http.StatusOK)
	if page.Total != 1 || !slices.Equal(page.names(), []string{"100%进度"}) {
		t.Fatalf("q=%% = total %d %v, 期望 total 1 [100%%进度]", page.Total, page.names())
	}

	// _ 当字面量，不匹配 axb
	page = getTagList(t, ts, "?q=a_b", http.StatusOK)
	if page.Total != 1 || !slices.Equal(page.names(), []string{"a_b"}) {
		t.Fatalf("q=a_b = total %d %v, 期望 total 1 [a_b]", page.Total, page.names())
	}

	// 搜索 + 分页组合：total 是匹配总数，不是当页条数
	page = getTagList(t, ts, "?q="+url.QueryEscape("工作")+"&limit=1&offset=1", http.StatusOK)
	if page.Total != 2 || !slices.Equal(page.names(), []string{"工作台"}) {
		t.Fatalf("搜索分页 = total %d %v, 期望 total 2 [工作台]", page.Total, page.names())
	}

	// 搜不到 → 空数组
	page = getTagList(t, ts, "?q="+url.QueryEscape("不存在"), http.StatusOK)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("搜不到 = total %d, items %d, 期望 0 / 0", page.Total, len(page.Items))
	}
}

// TestTagListNames names 批量精确取名：trim 去空、未登记忽略、按 name 升序、优先于 q/limit/offset
func TestTagListNames(t *testing.T) {
	store := newMockTagStore()
	mustCreateTags(t, store, "工作", "工作台", "备份")
	ts := setupTags(t, store)

	// 乱序 + 前后空格 + 空项 + 未登记的名字
	page := getTagList(t, ts, "?names="+url.QueryEscape(" 工作台 , 工作 ,, 不存在 "), http.StatusOK)
	if page.Total != 2 || !slices.Equal(page.names(), []string{"工作", "工作台"}) {
		t.Fatalf("names = total %d %v, 期望 total 2 [工作 工作台]", page.Total, page.names())
	}

	// names 优先：q 与 limit/offset 被忽略（limit=1 也不会截断）
	page = getTagList(t, ts, "?names="+url.QueryEscape("工作,备份")+"&q=zzz&limit=1&offset=9", http.StatusOK)
	// 排序按 name 升序（UTF-8 字节序：备 < 工），与存储层 ORDER BY name 一致
	if page.Total != 2 || !slices.Equal(page.names(), []string{"备份", "工作"}) {
		t.Fatalf("names 优先 = total %d %v, 期望 total 2 [备份 工作]", page.Total, page.names())
	}
	// names 优先时非法 limit 也不报错
	page = getTagList(t, ts, "?names="+url.QueryEscape("备份")+"&limit=abc", http.StatusOK)
	if page.Total != 1 || !slices.Equal(page.names(), []string{"备份"}) {
		t.Fatalf("names + 非法 limit = total %d %v, 期望 total 1 [备份]", page.Total, page.names())
	}

	// 全是空项 → 200 + 空数组
	page = getTagList(t, ts, "?names="+url.QueryEscape(", ,"), http.StatusOK)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("空 names = total %d, items %d, 期望 0 / 0", page.Total, len(page.Items))
	}
}

// TestTagListBadParams 分页参数越界 400；names 超过 100 个 400
func TestTagListBadParams(t *testing.T) {
	store := newMockTagStore()
	mustCreateTags(t, store, "工作")
	ts := setupTags(t, store)

	for _, query := range []string{"?limit=0", "?limit=-1", "?limit=201", "?offset=-1", "?limit=abc", "?offset=x"} {
		if msg := doJSONErr(t, "GET", ts.URL+"/api/tags"+query, "", http.StatusBadRequest); msg != "分页参数不合法" {
			t.Fatalf("%s 响应 = %q, 期望 分页参数不合法", query, msg)
		}
	}

	// 边界：limit=200 合法
	getTagList(t, ts, "?limit=200", http.StatusOK)

	// 边界：100 个 names 合法，101 个 400
	names := make([]string, 100)
	for i := range names {
		names[i] = "n" + strconv.Itoa(i)
	}
	getTagList(t, ts, "?names="+url.QueryEscape(strings.Join(names, ",")), http.StatusOK)

	tooMany := append(slices.Clone(names), "n100")
	msg := doJSONErr(t, "GET", ts.URL+"/api/tags?names="+url.QueryEscape(strings.Join(tooMany, ",")), "", http.StatusBadRequest)
	if msg != "names 数量过多" {
		t.Fatalf("101 个 names 响应 = %q, 期望 names 数量过多", msg)
	}
}

// TestTagCreate POST 201，名字 trim，未给颜色时由存储层补齐
