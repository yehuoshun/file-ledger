package test

import (
	"context"
	"testing"

	"encoding/json"
	"file-ledger/internal/tag"
	"net/http"
)

func TestTagCreate(t *testing.T) {
	ts := setupTags(t, newMockTagStore())

	resp := doJSON(t, "POST", ts.URL+"/api/tags", `{"name":"  工作  "}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST = %d, 期望 201", resp.StatusCode)
	}
	var created tag.Tag
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("解析新增响应失败: %v", err)
	}
	if created.ID == "" || created.Name != "工作" {
		t.Fatalf("新增返回异常: %+v", created)
	}
	if created.BG == "" || created.FG == "" {
		t.Fatalf("配色未补齐: %+v", created)
	}
}

// TestTagConflict 重名 409
func TestTagConflict(t *testing.T) {
	ts := setupTags(t, newMockTagStore())

	resp := doJSON(t, "POST", ts.URL+"/api/tags", `{"name":"工作","bg":"#d4eaff","fg":"#1565c0"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("首次新增 = %d, 期望 201", resp.StatusCode)
	}
	resp.Body.Close()

	if msg := doJSONErr(t, "POST", ts.URL+"/api/tags", `{"name":"工作"}`, http.StatusConflict); msg != "标签已存在" {
		t.Fatalf("409 响应 = %q, 期望 标签已存在", msg)
	}
}

// TestTagNameValidation 空名 / 超 32 字符 → 400
func TestTagNameValidation(t *testing.T) {
	ts := setupTags(t, newMockTagStore())

	doJSONErr(t, "POST", ts.URL+"/api/tags", `{"name":"   "}`, http.StatusBadRequest)
	doJSONErr(t, "POST", ts.URL+"/api/tags",
		`{"name":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, http.StatusBadRequest)
}

// TestTagUpdate 改名成功 200；不存在 404
func TestTagUpdate(t *testing.T) {
	store := newMockTagStore()
	created, err := store.Create(context.Background(), &tag.Tag{Name: "工作"})
	if err != nil {
		t.Fatalf("预置标签失败: %v", err)
	}
	ts := setupTags(t, store)

	resp := doJSON(t, "PUT", ts.URL+"/api/tags/"+created.ID, `{"name":"上班","bg":"#d4eaff","fg":"#1565c0"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT = %d, 期望 200", resp.StatusCode)
	}
	var updated tag.Tag
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		t.Fatalf("解析更新响应失败: %v", err)
	}
	if updated.Name != "上班" || updated.BG != "#d4eaff" {
		t.Fatalf("更新返回异常: %+v", updated)
	}

	if msg := doJSONErr(t, "PUT", ts.URL+"/api/tags/not-exist", `{"name":"x"}`, http.StatusNotFound); msg != "标签不存在" {
		t.Fatalf("404 响应 = %q, 期望 标签不存在", msg)
	}
}

// TestTagUpdatePartial PUT 是部分更新：只传 bg/fg 改色成功，只传 name 改名且保留配色
func TestTagUpdatePartial(t *testing.T) {
	store := newMockTagStore()
	created, err := store.Create(context.Background(), &tag.Tag{Name: "工作", BG: "#d4eaff", FG: "#1565c0"})
	if err != nil {
		t.Fatalf("预置标签失败: %v", err)
	}
	ts := setupTags(t, store)

	// 只改色（前端 recolorTag 的真实请求）：不能因为缺 name 被 400
	resp := doJSON(t, "PUT", ts.URL+"/api/tags/"+created.ID, `{"bg":"#fae3c8","fg":"#b35d0a"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("只改色 PUT = %d, 期望 200", resp.StatusCode)
	}
	var recolored tag.Tag
	if err := json.NewDecoder(resp.Body).Decode(&recolored); err != nil {
		t.Fatalf("解析改色响应失败: %v", err)
	}
	if recolored.Name != "工作" || recolored.BG != "#fae3c8" || recolored.FG != "#b35d0a" {
		t.Fatalf("改色后 = %+v, 期望名字不变、颜色更新", recolored)
	}

	// 只改名：配色沿用旧值
	resp = doJSON(t, "PUT", ts.URL+"/api/tags/"+created.ID, `{"name":"上班"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("只改名 PUT = %d, 期望 200", resp.StatusCode)
	}
	var renamed tag.Tag
	if err := json.NewDecoder(resp.Body).Decode(&renamed); err != nil {
		t.Fatalf("解析改名响应失败: %v", err)
	}
	if renamed.Name != "上班" || renamed.BG != "#fae3c8" || renamed.FG != "#b35d0a" {
		t.Fatalf("改名后 = %+v, 期望新名字、旧配色", renamed)
	}
}

// TestTagNonUUIDID 非 UUID 的路径 id 按「不存在」处理：PUT/DELETE → 404，而不是 500
func TestTagNonUUIDID(t *testing.T) {
	ts := setupTags(t, newMockTagStore())

	if msg := doJSONErr(t, "PUT", ts.URL+"/api/tags/not-a-uuid", `{"name":"x"}`, http.StatusNotFound); msg != "标签不存在" {
		t.Fatalf("PUT 非 UUID id = %q, 期望 标签不存在", msg)
	}
	if msg := doJSONErr(t, "DELETE", ts.URL+"/api/tags/not-a-uuid", "", http.StatusNotFound); msg != "标签不存在" {
		t.Fatalf("DELETE 非 UUID id = %q, 期望 标签不存在", msg)
	}
}

// TestTagDelete DELETE 204，重复删除 404
func TestTagDelete(t *testing.T) {
	store := newMockTagStore()
	created, err := store.Create(context.Background(), &tag.Tag{Name: "备份"})
	if err != nil {
		t.Fatalf("预置标签失败: %v", err)
	}
	ts := setupTags(t, store)

	resp := doJSON(t, "DELETE", ts.URL+"/api/tags/"+created.ID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE = %d, 期望 204", resp.StatusCode)
	}
	resp.Body.Close()

	doJSONErr(t, "DELETE", ts.URL+"/api/tags/"+created.ID, "", http.StatusNotFound)
}
