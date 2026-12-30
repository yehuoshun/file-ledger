package test

import (
	"testing"

	"encoding/json"
	"file-ledger/internal/registry"
	"net/http"
)

func TestRegistryNonUUIDID(t *testing.T) {
	ts := setup(t, newMockStore())

	if msg := doJSONErr(t, "PUT", ts.URL+"/api/registry/not-a-uuid",
		`{"alias":"x","isDir":true,"paths":[]}`, http.StatusNotFound); msg != "条目不存在" {
		t.Fatalf("PUT 非 UUID id = %q, 期望 条目不存在", msg)
	}
	if msg := doJSONErr(t, "DELETE", ts.URL+"/api/registry/not-a-uuid", "", http.StatusNotFound); msg != "条目不存在" {
		t.Fatalf("DELETE 非 UUID id = %q, 期望 条目不存在", msg)
	}
}

// parentId 空串等同顶层（201 且返回不带 parentId）
func TestRegistryParentValidation(t *testing.T) {
	ts := setup(t, newMockStore())

	const ghost = "00000000-0000-7000-8000-000000000000"
	if msg := doJSONErr(t, "POST", ts.URL+"/api/registry",
		`{"alias":"orphan","isDir":true,"parentId":"`+ghost+`","paths":[]}`, http.StatusBadRequest); msg != "父条目不存在" {
		t.Fatalf("POST 不存在父级 = %q, 期望 父条目不存在", msg)
	}

	folder := postEntry(t, ts.URL, `{"alias":"proj","isDir":true,"paths":[]}`)
	if msg := doJSONErr(t, "PUT", ts.URL+"/api/registry/"+folder.ID,
		`{"alias":"proj","isDir":true,"parentId":"`+ghost+`","paths":[]}`, http.StatusBadRequest); msg != "父条目不存在" {
		t.Fatalf("PUT 不存在父级 = %q, 期望 父条目不存在", msg)
	}

	// 空串 = 顶层：201 且返回条目 parentId 为空（omitempty 不输出）
	resp := doJSON(t, "POST", ts.URL+"/api/registry", `{"alias":"empty-parent","isDir":true,"parentId":"","paths":[]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST parentId 空串 = %d, 期望 201", resp.StatusCode)
	}
	var created registry.Entry
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("解析新增响应失败: %v", err)
	}
	if created.ParentID != nil {
		t.Fatalf("parentId 空串入库后 = %q, 期望顶层（nil）", *created.ParentID)
	}
}

// TestRegistryParentCycle 成环校验：父级不能是自己，也不能是自己的子孙（400），合法层级照常
func TestRegistryParentCycle(t *testing.T) {
	ts := setup(t, newMockStore())

	root := postEntry(t, ts.URL, `{"alias":"root","isDir":true,"paths":[]}`)
	child := postEntry(t, ts.URL, `{"alias":"child","isDir":true,"parentId":"`+root.ID+`","paths":[]}`)
	grand := postEntry(t, ts.URL, `{"alias":"grand","isDir":true,"parentId":"`+child.ID+`","paths":[]}`)

	const cycleMsg = "父条目不能是自己或自己的子级"
	for _, tc := range []struct{ name, parent string }{
		{"父级=自己", root.ID},
		{"父级=直接子级", child.ID},
		{"父级=孙级", grand.ID},
	} {
		if msg := doJSONErr(t, "PUT", ts.URL+"/api/registry/"+root.ID,
			`{"alias":"root","isDir":true,"parentId":"`+tc.parent+`","paths":[]}`, http.StatusBadRequest); msg != cycleMsg {
			t.Fatalf("%s = %q, 期望 %q", tc.name, msg, cycleMsg)
		}
	}

	// 合法：孙级挪到根下、子级改成顶层（不在自己的祖先链上）
	doJSON(t, "PUT", ts.URL+"/api/registry/"+grand.ID,
		`{"alias":"grand","isDir":true,"parentId":"`+root.ID+`","paths":[]}`).Body.Close()
	doJSON(t, "PUT", ts.URL+"/api/registry/"+child.ID,
		`{"alias":"child","isDir":true,"paths":[]}`).Body.Close()
}

// TestRegistryAliasPerParent 别名同一父级下唯一：不同文件夹可同名，同一文件夹重名 409，顶层与子级互不影响
func TestRegistryAliasPerParent(t *testing.T) {
	ts := setup(t, newMockStore())

	f1 := postEntry(t, ts.URL, `{"alias":"f1","isDir":true,"paths":[]}`)
	f2 := postEntry(t, ts.URL, `{"alias":"f2","isDir":true,"paths":[]}`)

	postEntry(t, ts.URL, `{"alias":"dup","isDir":true,"parentId":"`+f1.ID+`","paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"dup","isDir":true,"parentId":"`+f2.ID+`","paths":[]}`)
	postEntry(t, ts.URL, `{"alias":"dup","isDir":true,"paths":[]}`) // 顶层同名不算冲突

	if msg := doJSONErr(t, "POST", ts.URL+"/api/registry",
		`{"alias":"dup","isDir":true,"parentId":"`+f1.ID+`","paths":[]}`, http.StatusConflict); msg != "别名已存在" {
		t.Fatalf("同一父级重名 = %q, 期望 别名已存在", msg)
	}
}
