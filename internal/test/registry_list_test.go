package test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"encoding/json"
	"net/http"
	"net/url"
)

func TestRegistryListPaging(t *testing.T) {
	ts := setup(t, newMockStore())

	postEntry(t, ts.URL, `{"alias":"zeta","isDir":false,"paths":[{"type":"local","path":"D:\\z"}]}`)
	postEntry(t, ts.URL, `{"alias":"alpha","isDir":false,"paths":[{"type":"local","path":"D:\\a"}]}`)
	postEntry(t, ts.URL, `{"alias":"box","isDir":true,"paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"beta","isDir":false,"paths":[{"type":"local","path":"D:\\b"}]}`)

	items, total := getList(t, ts.URL+"/api/registry")
	if total != 4 || len(items) != 4 {
		t.Fatalf("默认页 total/len = %d/%d, 期望 4/4", total, len(items))
	}
	wantOrder := []string{"box", "alpha", "beta", "zeta"}
	if got := aliasesOf(items); !slices.Equal(got, wantOrder) {
		t.Fatalf("排序 = %v, 期望 %v（文件夹优先 + alias 升序）", got, wantOrder)
	}

	// 第二页：limit=2&offset=2 → beta/zeta，total 仍为匹配总数 4
	items, total = getList(t, ts.URL+"/api/registry?limit=2&offset=2")
	if total != 4 {
		t.Fatalf("第二页 total = %d, 期望 4", total)
	}
	if got := aliasesOf(items); !slices.Equal(got, []string{"beta", "zeta"}) {
		t.Fatalf("第二页 = %v, 期望 [beta zeta]", got)
	}

	// offset 超出范围 → 空页，total 不变
	items, total = getList(t, ts.URL+"/api/registry?offset=99")
	if total != 4 || len(items) != 0 {
		t.Fatalf("超范围页 total/len = %d/%d, 期望 4/0", total, len(items))
	}

	// limit 上限 200 合法
	if _, total = getList(t, ts.URL+"/api/registry?limit=200"); total != 4 {
		t.Fatalf("limit=200 total = %d, 期望 4", total)
	}
}

// TestRegistryListParent 顶层与子级：parent_id 缺省 = 顶层，给 uuid = 直接子条目，未知 uuid = 空
func TestRegistryListParent(t *testing.T) {
	ts := setup(t, newMockStore())

	folder := postEntry(t, ts.URL, `{"alias":"proj","isDir":true,"paths":[]}`)
	childFile := postEntry(t, ts.URL, `{"alias":"a-child","isDir":false,"parentId":"`+folder.ID+`","paths":[{"type":"local","path":"D:\\a"}]}`)
	postEntry(t, ts.URL, `{"alias":"z-child","isDir":true,"parentId":"`+folder.ID+`","paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"top","isDir":false,"paths":[{"type":"local","path":"D:\\t"}]}`)

	// 缺省 / 空串 = 顶层：只有 proj 和 top
	for _, query := range []string{"", "?parent_id="} {
		items, total := getList(t, ts.URL+"/api/registry"+query)
		if total != 2 || len(items) != 2 {
			t.Fatalf("顶层%s total/len = %d/%d, 期望 2/2", query, total, len(items))
		}
		if got := aliasesOf(items); !slices.Equal(got, []string{"proj", "top"}) {
			t.Fatalf("顶层%s = %v, 期望 [proj top]", query, got)
		}
	}

	// 子级：两个子条目，文件夹 z-child 优先于文件 a-child
	items, total := getList(t, ts.URL+"/api/registry?parent_id="+folder.ID)
	if total != 2 {
		t.Fatalf("子级 total = %d, 期望 2", total)
	}
	if got := aliasesOf(items); !slices.Equal(got, []string{"z-child", "a-child"}) {
		t.Fatalf("子级 = %v, 期望 [z-child a-child]", got)
	}
	if items[1].ID != childFile.ID {
		t.Fatalf("子条目 id = %q, 期望 %q", items[1].ID, childFile.ID)
	}

	// 不存在的 uuid：不报错，空 items + total 0
	items, total = getList(t, ts.URL+"/api/registry?parent_id=00000000-0000-7000-8000-000000000000")
	if total != 0 || len(items) != 0 {
		t.Fatalf("未知 parent_id total/len = %d/%d, 期望 0/0", total, len(items))
	}

	// 非法 uuid 文本：同样按查不到处理（不 500）
	items, total = getList(t, ts.URL+"/api/registry?parent_id=not-a-uuid")
	if total != 0 || len(items) != 0 {
		t.Fatalf("非法 parent_id total/len = %d/%d, 期望 0/0", total, len(items))
	}
}

// TestRegistryListSearch q：alias / note / tags 包含匹配、大小写不敏感、通配符按字面
func TestRegistryListSearch(t *testing.T) {
	ts := setup(t, newMockStore())

	postEntry(t, ts.URL, `{"alias":"项目文档","note":"季度报告","isDir":true,"paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"Game","note":"Steam 游戏","isDir":false,"paths":[{"type":"local","path":"D:\\g"}]}`)
	postEntry(t, ts.URL, `{"alias":"100_备份","note":"","isDir":true,"paths":[]}`)
	// 只靠标签才能命中：alias/note 都不含 archive 或 归档
	postEntry(t, ts.URL, `{"alias":"old-project","note":"历史","isDir":true,"tags":["Archive","归档"],"paths":[]}`)

	// 命中 alias
	items, total := getList(t, ts.URL+"/api/registry?q="+url.QueryEscape("文档"))
	if total != 1 || items[0].Alias != "项目文档" {
		t.Fatalf("q=文档 total/items = %d/%v, 期望命中 项目文档", total, aliasesOf(items))
	}

	// 命中 note，且大小写不敏感（steam → Steam）
	items, total = getList(t, ts.URL+"/api/registry?q=steam")
	if total != 1 || items[0].Alias != "Game" {
		t.Fatalf("q=steam total/items = %d/%v, 期望命中 Game（note 命中）", total, aliasesOf(items))
	}

	// 命中 tags（jsonb 数组任一元素），且大小写不敏感（archive → Archive）
	items, total = getList(t, ts.URL+"/api/registry?q=archive")
	if total != 1 || items[0].Alias != "old-project" {
		t.Fatalf("q=archive total/items = %d/%v, 期望命中 old-project（标签命中）", total, aliasesOf(items))
	}

	// 命中中文标签
	items, total = getList(t, ts.URL+"/api/registry?q="+url.QueryEscape("归档"))
	if total != 1 || items[0].Alias != "old-project" {
		t.Fatalf("q=归档 total/items = %d/%v, 期望命中 old-project（标签命中）", total, aliasesOf(items))
	}

	// 下划线按字面匹配（不当通配符）：q=_ 只命中 alias 含 _ 的
	items, total = getList(t, ts.URL+"/api/registry?q="+url.QueryEscape("_"))
	if total != 1 || items[0].Alias != "100_备份" {
		t.Fatalf("q=_ total/items = %d/%v, 期望只命中 100_备份", total, aliasesOf(items))
	}

	// 百分号按字面匹配：没有别名含 % → 0 条
	if _, total = getList(t, ts.URL+"/api/registry?q="+url.QueryEscape("%")); total != 0 {
		t.Fatalf("q=%% total = %d, 期望 0（通配符应按字面）", total)
	}

	// 空白 q 视为不过滤
	if _, total = getList(t, ts.URL+"/api/registry?q="+url.QueryEscape("   ")); total != 4 {
		t.Fatalf("q=空白 total = %d, 期望 4", total)
	}
}

// TestRegistryListIsDir is_dir 过滤：true/false，非法值 400
func TestRegistryListIsDir(t *testing.T) {
	ts := setup(t, newMockStore())

	postEntry(t, ts.URL, `{"alias":"folder","isDir":true,"paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"file","isDir":false,"paths":[{"type":"local","path":"D:\\f"}]}`)

	items, total := getList(t, ts.URL+"/api/registry?is_dir=true")
	if total != 1 || items[0].Alias != "folder" || !items[0].IsDir {
		t.Fatalf("is_dir=true total/items = %d/%v, 期望只有 folder", total, aliasesOf(items))
	}
	items, total = getList(t, ts.URL+"/api/registry?is_dir=false")
	if total != 1 || items[0].Alias != "file" || items[0].IsDir {
		t.Fatalf("is_dir=false total/items = %d/%v, 期望只有 file", total, aliasesOf(items))
	}

	for _, bad := range []string{"yes", "1", "TRUE"} {
		resp := doJSON(t, "GET", ts.URL+"/api/registry?is_dir="+bad, "")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("is_dir=%s = %d, 期望 400", bad, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

// TestRegistryListBadParams 分页参数不合法统一 400 + {"error":"分页参数不合法"}
func TestRegistryListBadParams(t *testing.T) {
	ts := setup(t, newMockStore())

	for _, query := range []string{"limit=0", "limit=-1", "limit=201", "limit=abc", "offset=-1", "offset=abc"} {
		resp := doJSON(t, "GET", ts.URL+"/api/registry?"+query, "")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s = %d, 期望 400", query, resp.StatusCode)
		}
		var body map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			resp.Body.Close()
			t.Fatalf("%s 解析错误响应失败: %v", query, err)
		}
		resp.Body.Close()
		if body["error"] != "分页参数不合法" {
			t.Fatalf("%s error = %q, 期望 分页参数不合法", query, body["error"])
		}
	}
}

// TestRegistryFolders folders 轻量列表：只有文件夹、形状 id/alias/parentId、按 alias 升序
func TestRegistryFolders(t *testing.T) {
	ts := setup(t, newMockStore())

	parent := postEntry(t, ts.URL, `{"alias":"alpha-folder","isDir":true,"paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"beta-folder","isDir":true,"parentId":"`+parent.ID+`","paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"z-file.txt","isDir":false,"paths":[{"type":"local","path":"D:\\z"}]}`)

	resp := doJSON(t, "GET", ts.URL+"/api/registry/folders", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/registry/folders = %d, 期望 200", resp.StatusCode)
	}
	var list struct {
		Items []folderRef `json:"items"`
		Total int         `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		resp.Body.Close()
		t.Fatalf("解析文件夹列表失败: %v", err)
	}
	resp.Body.Close()

	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("folders total/len = %d/%d, 期望 2/2（不含文件）", list.Total, len(list.Items))
	}
	if list.Items[0].Alias != "alpha-folder" || list.Items[1].Alias != "beta-folder" {
		t.Fatalf("folders 排序 = %q,%q, 期望 alpha-folder,beta-folder", list.Items[0].Alias, list.Items[1].Alias)
	}
	if list.Items[0].ID == "" || list.Items[1].ID == "" {
		t.Fatalf("folders id 为空: %+v", list.Items)
	}
	if list.Items[0].ParentID != nil {
		t.Fatalf("顶层文件夹 parentId = %v, 期望 null", *list.Items[0].ParentID)
	}
	if list.Items[1].ParentID == nil || *list.Items[1].ParentID != parent.ID {
		t.Fatalf("子文件夹 parentId = %v, 期望 %q", list.Items[1].ParentID, parent.ID)
	}

	// 原始 JSON 必须显式带 parentId:null，前端靠它判断根级
	resp = doJSON(t, "GET", ts.URL+"/api/registry/folders", "")
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		resp.Body.Close()
		t.Fatalf("读取原始响应失败: %v", err)
	}
	resp.Body.Close()
	if !strings.Contains(string(raw), `"parentId":null`) {
		t.Fatalf("响应里缺少 parentId:null: %s", raw)
	}
}
