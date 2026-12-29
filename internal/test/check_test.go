package test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"file-ledger/internal/api"
	"file-ledger/internal/registry"
)

// fakePathChecker 路径巡检假实现：只验证路由与响应编码，巡检逻辑由 internal/registry 单测覆盖
type fakePathChecker struct {
	summary    registry.CheckSummary
	entry      *registry.Entry
	allErr     error
	entryErr   error
	entryID    string
	allCalls   int
	entryCalls int
}

func (f *fakePathChecker) CheckAll(_ context.Context) (registry.CheckSummary, error) {
	f.allCalls++
	if f.allErr != nil {
		return registry.CheckSummary{}, f.allErr
	}
	return f.summary, nil
}

func (f *fakePathChecker) CheckEntry(_ context.Context, id string) (*registry.Entry, error) {
	f.entryCalls++
	f.entryID = id
	if f.entryErr != nil {
		return nil, f.entryErr
	}
	return f.entry, nil
}

func setupCheck(t *testing.T, checker api.PathChecker) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	api.RegisterCheckRoutes(mux, checker)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestCheckAllRoute(t *testing.T) {
	fc := &fakePathChecker{summary: registry.CheckSummary{
		Checked: 3, OK: 1, Missing: 1, Unverified: 1, CheckedAt: "2026-12-29T08:00:00Z",
	}}
	ts := setupCheck(t, fc)

	resp := doJSON(t, "POST", ts.URL+"/api/registry/check", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/registry/check = %d, 期望 200", resp.StatusCode)
	}
	var got registry.CheckSummary
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("解析巡检汇总失败: %v", err)
	}
	if got != fc.summary {
		t.Fatalf("汇总 = %+v, 期望 %+v", got, fc.summary)
	}
	if fc.allCalls != 1 {
		t.Fatalf("CheckAll 调用次数 = %d, 期望 1", fc.allCalls)
	}

	// 方法不匹配应被 mux 拒绝
	bad := doJSON(t, "GET", ts.URL+"/api/registry/check", "")
	defer bad.Body.Close()
	if bad.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/registry/check = %d, 期望 405", bad.StatusCode)
	}
}

func TestCheckAllRouteError(t *testing.T) {
	fc := &fakePathChecker{allErr: errors.New("数据库不可用")}
	ts := setupCheck(t, fc)

	resp := doJSON(t, "POST", ts.URL+"/api/registry/check", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("巡检失败 = %d, 期望 500", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body["error"] == "" {
		t.Fatalf("错误响应缺少 error 字段: body=%v err=%v", body, err)
	}
}

func TestCheckEntryRoute(t *testing.T) {
	entry := &registry.Entry{
		ID: "11111111-1111-4111-8111-111111111111", Alias: "资料", Paths: []registry.Path{
			{Type: "local", Path: `D:\docs`},
		}, CheckStatus: registry.CheckStatusOK, CheckedAt: "2026-12-29T08:00:00Z",
		PathChecks: []registry.PathCheck{{Type: "local", Path: `D:\docs`, Status: registry.PathStatusOK}},
	}
	fc := &fakePathChecker{entry: entry}
	ts := setupCheck(t, fc)

	resp := doJSON(t, "POST", ts.URL+"/api/registry/"+entry.ID+"/check", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST 单条巡检 = %d, 期望 200", resp.StatusCode)
	}
	var got registry.Entry
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("解析条目失败: %v", err)
	}
	if got.ID != entry.ID || got.CheckStatus != registry.CheckStatusOK || len(got.PathChecks) != 1 {
		t.Fatalf("响应条目 = %+v, 期望含巡检字段", got)
	}
	if fc.entryID != entry.ID || fc.entryCalls != 1 {
		t.Fatalf("CheckEntry 入参 id=%q calls=%d, 期望 %q 1 次", fc.entryID, fc.entryCalls, entry.ID)
	}
}

func TestCheckEntryRouteNotFound(t *testing.T) {
	fc := &fakePathChecker{entryErr: registry.ErrNotFound}
	ts := setupCheck(t, fc)

	resp := doJSON(t, "POST", ts.URL+"/api/registry/11111111-1111-4111-8111-111111111111/check", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在条目巡检 = %d, 期望 404", resp.StatusCode)
	}
}
