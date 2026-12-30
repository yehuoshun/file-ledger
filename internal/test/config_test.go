package test

import (
	"io"
	"os"
	"strings"
	"testing"

	"encoding/json"
	"file-ledger/internal/api"
	"file-ledger/internal/config"
	"net/http"
	"net/http/httptest"
	"path/filepath"
)

// configResp GET/PUT /api/config 的响应形状（契约断言用；database 保留原始 map 便于查字段）
type configResp struct {
	Host            string         `json:"host"`
	Port            int            `json:"port"`
	DefaultDrive    string         `json:"default_drive"`
	ThumbCache      string         `json:"thumb_cache"`
	Database        map[string]any `json:"database"`
	RestartRequired []string       `json:"restartRequired"`
	RestartPending  []string       `json:"restartPending"`
	raw             string
}

// setupConfig 用临时目录里的 config.json 起配置路由（不碰真实运行配置）
func setupConfig(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	store, err := config.Load(path)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	mux := http.NewServeMux()
	api.RegisterConfigRoutes(mux, store)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, path
}

// readConfig 请求 GET /api/config 并解析
func readConfig(t *testing.T, ts *httptest.Server) configResp {
	t.Helper()
	resp := doJSON(t, "GET", ts.URL+"/api/config", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/config = %d, 期望 200", resp.StatusCode)
	}
	var got configResp
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("解析配置响应失败: %v", err)
	}
	return got
}

// putConfig 请求 PUT /api/config，断言状态码并返回响应体原文
func putConfig(t *testing.T, ts *httptest.Server, body string, wantStatus int) string {
	t.Helper()
	resp := doJSON(t, "PUT", ts.URL+"/api/config", body)
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("PUT %s = %d, 期望 %d", body, resp.StatusCode, wantStatus)
	}
	var buf strings.Builder
	if _, err := io.Copy(&buf, resp.Body); err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	return buf.String()
}

// TestConfigGetShape GET 返回可展示字段，数据库密码绝不外泄
func TestConfigGetShape(t *testing.T) {
	ts, _ := setupConfig(t)
	got := readConfig(t, ts)

	if got.Host != "127.0.0.1" || got.Port != 18765 || got.DefaultDrive != "Z:" || got.ThumbCache != "data/thumbs" {
		t.Fatalf("顶层配置 = %+v, 期望默认值", got)
	}
	for _, key := range []string{"host", "port", "user", "dbname", "hasPassword"} {
		if _, ok := got.Database[key]; !ok {
			t.Fatalf("database 缺少字段 %q: %v", key, got.Database)
		}
	}
	if _, leaked := got.Database["password"]; leaked {
		t.Fatalf("database 不应返回 password: %v", got.Database)
	}
	if got.Database["hasPassword"] != true {
		t.Fatalf("hasPassword = %v, 默认配置已设置密码应为 true", got.Database["hasPassword"])
	}
	// 需重启生效的字段要显式列出
	if strings.Join(got.RestartRequired, ",") != "port,database" {
		t.Fatalf("restartRequired = %v, 期望 [port database]", got.RestartRequired)
	}
}

// TestConfigPutPersists PUT 后 GET 生效，且写回文件
func TestConfigPutPersists(t *testing.T) {
	ts, path := setupConfig(t)

	body := putConfig(t, ts, `{"port":19000,"default_drive":"y:","thumb_cache":"cache/thumbs",
		"database":{"host":"localhost","port":5544,"user":"admin","dbname":"ledger2"}}`, http.StatusOK)
	if strings.Contains(body, "password") {
		t.Fatalf("PUT 响应不应含 password: %s", body)
	}

	got := readConfig(t, ts)
	if got.Port != 19000 || got.DefaultDrive != "Y:" || got.ThumbCache != "cache/thumbs" {
		t.Fatalf("PUT 后顶层配置 = %+v", got)
	}
	if got.Database["host"] != "localhost" || got.Database["port"] != float64(5544) ||
		got.Database["user"] != "admin" || got.Database["dbname"] != "ledger2" {
		t.Fatalf("PUT 后 database = %v", got.Database)
	}
	if got.Database["hasPassword"] != true {
		t.Fatalf("未传密码时应保留原密码，hasPassword 应为 true: %v", got.Database)
	}

	// 落盘：文件里能读到新值
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读配置文件失败: %v", err)
	}
	for _, want := range []string{`"port": 19000`, `"default_drive": "Y:"`, `"dbname": "ledger2"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("配置文件缺少 %s:\n%s", want, raw)
		}
	}

	// 部分更新：只改端口，其它字段保持
	putConfig(t, ts, `{"port":19111}`, http.StatusOK)
	got = readConfig(t, ts)
	if got.Port != 19111 || got.DefaultDrive != "Y:" || got.Database["dbname"] != "ledger2" {
		t.Fatalf("部分更新后被清掉其它字段: %+v", got)
	}
}

// TestConfigPutPassword password 为空 = 不改；非空 = 改（依然不外泄）
