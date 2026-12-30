// Package test 开发期自检测试（沙箱用，黑盒：只测导出 API）。
// 与主代码分目录存放，不影响日常浏览；go test ./... 仍会执行。
package test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"encoding/json"
	"file-ledger/internal/api"
	"file-ledger/internal/registry"
	"net/http"
	"net/http/httptest"
)

// mockStore 内存版 RegistryStore（黑盒实现导出接口）。
// 语义与真库对齐：id 为 UUID 形状、别名同一父级下唯一、父条目必须存在。
type mockStore struct {
	items map[string]registry.Entry // key = id
	next  int
}

func newMockStore() *mockStore {
	return &mockStore{items: map[string]registry.Entry{}}
}

// sameParent 两个 parentId 是否指向同一父级（nil 与空串都算顶层）
func sameParent(a, b *string) bool {
	norm := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return norm(a) == norm(b)
}

// aliasTaken 同一父级下是否已有同名条目（excludeID 用于更新时排除自己）
func (m *mockStore) aliasTaken(parentID *string, alias, excludeID string) bool {
	for _, e := range m.items {
		if e.ID != excludeID && e.Alias == alias && sameParent(e.ParentID, parentID) {
			return true
		}
	}
	return false
}

// checkParent 父条目存在性（与真库 store.checkParent 同语义）
func (m *mockStore) checkParent(parentID *string) error {
	if parentID == nil || *parentID == "" {
		return nil
	}
	if _, ok := m.items[*parentID]; !ok {
		return registry.ErrParentNotFound
	}
	return nil
}

// checkParentCycle 与真实 Store 同口径：新父级不能是自己或自己的子孙
func (m *mockStore) checkParentCycle(id string, parentID *string) error {
	if parentID == nil || *parentID == "" {
		return nil
	}
	for cur := *parentID; cur != ""; {
		if cur == id {
			return registry.ErrParentCycle
		}
		item, ok := m.items[cur]
		if !ok || item.ParentID == nil {
			break
		}
		cur = *item.ParentID
	}
	return nil
}

func (m *mockStore) List(_ context.Context) ([]registry.Entry, error) {
	out := make([]registry.Entry, 0, len(m.items))
	for _, e := range m.items {
		out = append(out, e)
	}
	return out, nil
}

// ListPaged 内存版分页：父级/关键字/类型过滤与真库同口径（文件夹优先 + alias 升序）
func (m *mockStore) ListPaged(_ context.Context, p registry.ListParams) ([]registry.Entry, int, error) {
	q := strings.ToLower(p.Q)
	matched := make([]registry.Entry, 0, len(m.items))
	for _, e := range m.items {
		if p.ParentID == nil || *p.ParentID == "" {
			if e.ParentID != nil && *e.ParentID != "" {
				continue
			}
		} else if e.ParentID == nil || *e.ParentID != *p.ParentID {
			continue
		}
		if p.IsDir != nil && e.IsDir != *p.IsDir {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Alias), q) &&
			!strings.Contains(strings.ToLower(e.Note), q) && !tagsContain(e.Tags, q) {
			continue
		}
		matched = append(matched, e)
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].IsDir != matched[j].IsDir {
			return matched[i].IsDir
		}
		return matched[i].Alias < matched[j].Alias
	})

	total := len(matched)
	start := p.Offset
	if start > total {
		start = total
	}
	end := total
	if p.Limit > 0 && start+p.Limit < end {
		end = start + p.Limit
	}
	page := make([]registry.Entry, 0, end-start)
	page = append(page, matched[start:end]...)
	return page, total, nil
}

// tagsContain 标签数组任一元素包含 needle（已小写）即命中，与真库 jsonb_array_elements_text 口径一致
func tagsContain(tags []string, needle string) bool {
	for _, name := range tags {
		if strings.Contains(strings.ToLower(name), needle) {
			return true
		}
	}
	return false
}

// ListFolders 内存版文件夹列表：只取 is_dir=true，按 alias 升序
func (m *mockStore) ListFolders(_ context.Context) ([]registry.FolderRef, error) {
	out := make([]registry.FolderRef, 0, len(m.items))
	for _, e := range m.items {
		if !e.IsDir {
			continue
		}
		out = append(out, registry.FolderRef{ID: e.ID, Alias: e.Alias, ParentID: e.ParentID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out, nil
}

func (m *mockStore) Create(_ context.Context, e *registry.Entry) (*registry.Entry, error) {
	if err := m.checkParent(e.ParentID); err != nil {
		return nil, err
	}
	if m.aliasTaken(e.ParentID, e.Alias, "") {
		return nil, registry.ErrAliasTaken
	}
	m.next++
	e.ID = fmt.Sprintf("00000000-0000-7000-8000-%012d", m.next)
	m.items[e.ID] = *e
	cp := *e
	return &cp, nil
}

func (m *mockStore) Update(_ context.Context, id string, e *registry.Entry) (*registry.Entry, error) {
	if _, ok := m.items[id]; !ok {
		return nil, registry.ErrNotFound
	}
	if err := m.checkParent(e.ParentID); err != nil {
		return nil, err
	}
	if err := m.checkParentCycle(id, e.ParentID); err != nil {
		return nil, err
	}
	if m.aliasTaken(e.ParentID, e.Alias, id) {
		return nil, registry.ErrAliasTaken
	}
	e.ID = id
	m.items[id] = *e
	cp := *e
	return &cp, nil
}

func (m *mockStore) Delete(_ context.Context, id string) error {
	if _, ok := m.items[id]; !ok {
		return registry.ErrNotFound
	}
	delete(m.items, id)
	return nil
}

// mockRegistrar 内存版 TagRegistrar：记录 Ensure 每次收到的标签名，便于断言归一结果
type mockRegistrar struct {
	calls [][]string
}

func newMockRegistrar() *mockRegistrar {
	return &mockRegistrar{}
}

func (m *mockRegistrar) Ensure(_ context.Context, names []string) error {
	m.calls = append(m.calls, append([]string(nil), names...))
	return nil
}

func setup(t *testing.T, store api.RegistryStore) *httptest.Server {
	t.Helper()
	return setupWith(t, store, newMockRegistrar())
}

// setupWith 可注入自定义标签登记 mock（默认用记录型 mockRegistrar）
func setupWith(t *testing.T, store api.RegistryStore, tags api.TagRegistrar) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	api.RegisterRegistryRoutes(mux, store, tags)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func doJSON(t *testing.T, method, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	return resp
}

func validEntry() string {
	return `{"alias":"文档","isDir":true,"size":"1.2 GB","note":"项目文档","tags":["工作"],"paths":[{"type":"local","path":"D:\\docs"}]}`
}

// postEntry 新增条目并返回服务端返回的条目（含 id）
func postEntry(t *testing.T, baseURL, body string) registry.Entry {
	t.Helper()
	resp := doJSON(t, "POST", baseURL+"/api/registry", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST = %d, 期望 201", resp.StatusCode)
	}
	var created registry.Entry
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("解析新增响应失败: %v", err)
	}
	return created
}

// listEntry 列表响应 {"items":[...],"total":N}
type listEntry struct {
	Items []registry.Entry `json:"items"`
	Total int              `json:"total"`
}

// folderRef 文件夹轻量列表响应里的单条
type folderRef struct {
	ID       string  `json:"id"`
	Alias    string  `json:"alias"`
	ParentID *string `json:"parentId"`
}

// getList 请求台账列表并断言 200，返回当页条目与 total
func getList(t *testing.T, rawURL string) ([]registry.Entry, int) {
	t.Helper()
	resp := doJSON(t, "GET", rawURL, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d, 期望 200", rawURL, resp.StatusCode)
	}
	var list listEntry
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("解析列表失败: %v", err)
	}
	return list.Items, list.Total
}

// aliasesOf 取条目别名序列，便于断言排序
func aliasesOf(items []registry.Entry) []string {
	out := make([]string, 0, len(items))
	for _, e := range items {
		out = append(out, e.Alias)
	}
	return out
}
