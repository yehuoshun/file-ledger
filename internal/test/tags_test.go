package test

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"encoding/json"
	"file-ledger/internal/api"
	"file-ledger/internal/tag"
	"net/http"
	"net/http/httptest"
)

// mockTagStore 内存版 TagStore（黑盒实现导出接口）
type mockTagStore struct {
	items map[string]tag.Tag // key = id
	seq   int
}

func newMockTagStore() *mockTagStore {
	return &mockTagStore{items: map[string]tag.Tag{}}
}

// sorted 按 name 升序返回全部标签（与存储层 ORDER BY name 对齐）
func (m *mockTagStore) sorted() []tag.Tag {
	out := make([]tag.Tag, 0, len(m.items))
	for _, t := range m.items {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b tag.Tag) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (m *mockTagStore) List(_ context.Context) ([]tag.Tag, error) {
	return m.sorted(), nil
}

// ListPaged 名字包含匹配（大小写不敏感）+ 分页；返回当页数据与匹配总数
func (m *mockTagStore) ListPaged(_ context.Context, q string, limit, offset int) ([]tag.Tag, int, error) {
	needle := strings.ToLower(q)
	matched := make([]tag.Tag, 0, len(m.items))
	for _, t := range m.sorted() {
		if strings.Contains(strings.ToLower(t.Name), needle) {
			matched = append(matched, t)
		}
	}
	total := len(matched)
	if offset >= total {
		return []tag.Tag{}, total, nil
	}
	end := offset + limit
	if end > total || end < offset {
		end = total
	}
	return matched[offset:end], total, nil
}

// ListByNames 名字批量精确取；没登记的名字忽略
func (m *mockTagStore) ListByNames(_ context.Context, names []string) ([]tag.Tag, error) {
	want := make(map[string]struct{}, len(names))
	for _, name := range names {
		want[name] = struct{}{}
	}
	out := make([]tag.Tag, 0, len(names))
	for _, t := range m.sorted() {
		if _, ok := want[t.Name]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *mockTagStore) Create(_ context.Context, t *tag.Tag) (*tag.Tag, error) {
	for _, exist := range m.items {
		if exist.Name == t.Name {
			return nil, tag.ErrNameTaken
		}
	}
	m.seq++
	t.ID = fmt.Sprintf("tag-%d", m.seq)
	if t.BG == "" {
		t.BG = "#fae3c8"
	}
	if t.FG == "" {
		t.FG = "#b35d0a"
	}
	t.CreatedAt = "2026-11-17T00:00:00Z"
	m.items[t.ID] = *t
	cp := *t
	return &cp, nil
}

// Update 部分更新：name 为空 = 不改名，bg/fg 为空 = 沿用旧配色（与真库语义一致）
func (m *mockTagStore) Update(_ context.Context, id string, t *tag.Tag) (*tag.Tag, error) {
	old, ok := m.items[id]
	if !ok {
		return nil, tag.ErrNotFound
	}
	if t.Name == "" {
		t.Name = old.Name
	}
	for _, exist := range m.items {
		if exist.ID != id && exist.Name == t.Name {
			return nil, tag.ErrNameTaken
		}
	}
	t.ID = id
	t.CreatedAt = old.CreatedAt
	if t.BG == "" {
		t.BG = old.BG
	}
	if t.FG == "" {
		t.FG = old.FG
	}
	m.items[id] = *t
	cp := *t
	return &cp, nil
}

func (m *mockTagStore) Delete(_ context.Context, id string) error {
	if _, ok := m.items[id]; !ok {
		return tag.ErrNotFound
	}
	delete(m.items, id)
	return nil
}

func setupTags(t *testing.T, store api.TagStore) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	api.RegisterTagRoutes(mux, store)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

// mustCreateTags 预置标签（顺序无关，返回按 name 排好的结果由接口决定）
func mustCreateTags(t *testing.T, store *mockTagStore, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := store.Create(context.Background(), &tag.Tag{Name: name}); err != nil {
			t.Fatalf("预置标签 %q 失败: %v", name, err)
		}
	}
}

// tagPage GET /api/tags 响应体：items 保留原始 map 以便校验字段齐全
type tagPage struct {
	Items []map[string]any `json:"items"`
	Total int              `json:"total"`
	raw   string
}

// names 当页标签名（保持返回顺序）
func (p tagPage) names() []string {
	out := make([]string, 0, len(p.Items))
	for _, item := range p.Items {
		name, _ := item["name"].(string)
		out = append(out, name)
	}
	return out
}

// getTagList 请求 GET /api/tags?<rawQuery>，断言状态码并解析 {items,total}
func getTagList(t *testing.T, ts *httptest.Server, rawQuery string, wantStatus int) tagPage {
	t.Helper()
	resp := doJSON(t, "GET", ts.URL+"/api/tags"+rawQuery, "")
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("GET /api/tags%s = %d, 期望 %d", rawQuery, resp.StatusCode, wantStatus)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	var page tagPage
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("解析 %s 响应失败: %v，原文 %s", rawQuery, err, body)
	}
	page.raw = string(body)
	return page
}

// doJSONErr 发请求并解析 {"error": msg}（非 2xx 响应体）
func doJSONErr(t *testing.T, method, url, body string, wantStatus int) string {
	t.Helper()
	resp := doJSON(t, method, url, body)
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s = %d, 期望 %d", method, url, resp.StatusCode, wantStatus)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("解析错误响应失败: %v", err)
	}
	return out["error"]
}

// TestTagListShape GET /api/tags 返回 {items,total}，字段齐全（前端标签色板直接消费）
