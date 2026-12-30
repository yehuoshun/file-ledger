package test

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"encoding/json"
	"file-ledger/internal/api"
	"file-ledger/internal/config"
	"net/http"
	"net/http/httptest"
	"path/filepath"
)

func TestConfigPutPassword(t *testing.T) {
	ts, path := setupConfig(t)

	putConfig(t, ts, `{"database":{"password":""}}`, http.StatusOK)
	got := readConfig(t, ts)
	if got.Database["hasPassword"] != true {
		t.Fatalf("空密码应保持原密码，hasPassword = %v", got.Database["hasPassword"])
	}

	putConfig(t, ts, `{"database":{"password":"s3cret"}}`, http.StatusOK)
	got = readConfig(t, ts)
	if got.Database["hasPassword"] != true {
		t.Fatalf("改密码后 hasPassword = %v", got.Database["hasPassword"])
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"s3cret"`) {
		t.Fatalf("新密码未落盘:\n%s", raw)
	}
}

// TestConfigPutRestartPending PUT 响应只回本次实际改到的启动期字段：
// 盘符 / 缓存目录下一请求即用 → 空；端口、数据库连接参数（含密码）→ 对应字段；值没变 → 空。
func TestConfigPutRestartPending(t *testing.T) {
	ts, _ := setupConfig(t)

	parse := func(body string) configResp {
		t.Helper()
		var got configResp
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("解析 PUT 响应失败: %v, body=%s", err, body)
		}
		return got
	}

	// 只改盘符 / 缓存目录：下一请求即用，不用重启
	if got := parse(putConfig(t, ts, `{"default_drive":"Y:","thumb_cache":"cache/thumbs"}`, http.StatusOK)); len(got.RestartPending) != 0 {
		t.Fatalf("只改盘符/缓存 restartPending = %v, 期望空", got.RestartPending)
	}
	// 改监听端口：port
	if got := parse(putConfig(t, ts, `{"port":19000}`, http.StatusOK)); strings.Join(got.RestartPending, ",") != "port" {
		t.Fatalf("改端口 restartPending = %v, 期望 [port]", got.RestartPending)
	}
	// 改数据库连接参数：database
	if got := parse(putConfig(t, ts, `{"database":{"host":"localhost","port":5544}}`, http.StatusOK)); strings.Join(got.RestartPending, ",") != "database" {
		t.Fatalf("改数据库参数 restartPending = %v, 期望 [database]", got.RestartPending)
	}
	// 只改数据库密码：连接串里有密码，同样要重启
	if got := parse(putConfig(t, ts, `{"database":{"password":"s3cret"}}`, http.StatusOK)); strings.Join(got.RestartPending, ",") != "database" {
		t.Fatalf("只改密码 restartPending = %v, 期望 [database]", got.RestartPending)
	}
	// 同时改：两个都列出
	body := putConfig(t, ts, `{"port":19001,"database":{"user":"admin"}}`, http.StatusOK)
	if got := parse(body); strings.Join(got.RestartPending, ",") != "port,database" {
		t.Fatalf("同时改 restartPending = %v, 期望 [port database]", got.RestartPending)
	}
	// 值没变（传了但与原值相同）：不算改动，不提示重启
	if got := parse(putConfig(t, ts, `{"port":19001}`, http.StatusOK)); len(got.RestartPending) != 0 {
		t.Fatalf("端口值未变 restartPending = %v, 期望空", got.RestartPending)
	}
	// GET 不带 restartPending（omitempty），restartRequired 仍固定列全量
	if got := readConfig(t, ts); len(got.RestartPending) != 0 || strings.Join(got.RestartRequired, ",") != "port,database" {
		t.Fatalf("GET restartPending/Required = %v/%v", got.RestartPending, got.RestartRequired)
	}
}

// TestConfigPutValidation 非法值一律 400，且配置不被改动
func TestConfigPutValidation(t *testing.T) {
	ts, _ := setupConfig(t)
	before := readConfig(t, ts)

	bad := []string{
		`{"port":0}`,
		`{"port":65536}`,
		`{"port":-1}`,
		`{"default_drive":"ZZ"}`,
		`{"default_drive":":"}`,
		`{"default_drive":"Z:\\"}`,
		`{"database":{"port":0}}`,
		`{"database":{"port":70000}}`,
		`{"database":{"dbname":""}}`,
		`{"database":{"dbname":"   "}}`,
		`{"database":{"host":""}}`,
		`{"database":{"user":" "}}`,
	}
	for _, body := range bad {
		msg := doJSONErr(t, "PUT", ts.URL+"/api/config", body, http.StatusBadRequest)
		if strings.TrimSpace(msg) == "" {
			t.Fatalf("%s 的 400 响应缺少中文错误消息", body)
		}
	}

	after := readConfig(t, ts)
	if after.Port != before.Port || after.DefaultDrive != before.DefaultDrive ||
		after.Database["dbname"] != before.Database["dbname"] || after.Database["port"] != before.Database["port"] {
		t.Fatalf("非法请求不应改动配置: before=%+v after=%+v", before, after)
	}
}

// TestConfigPutBadJSON 非法 JSON 400
func TestConfigPutBadJSON(t *testing.T) {
	ts, _ := setupConfig(t)
	for _, body := range []string{`{`, `not json`, `{"port":"abc"}`, `{"database":"x"}`} {
		if msg := doJSONErr(t, "PUT", ts.URL+"/api/config", body, http.StatusBadRequest); msg != "请求体不是合法 JSON" {
			t.Fatalf("%q 响应 = %q, 期望 请求体不是合法 JSON", body, msg)
		}
	}
}

// TestConfigKeepsUnknownFields 写回保留未知字段（用户手写的扩展项不丢）
func TestConfigKeepsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := `{"host":"127.0.0.1","port":18765,"default_drive":"Z:","thumb_cache":"data/thumbs",
		"future_flag":true,"database":{"host":"127.0.0.1","port":5432,"user":"postgres","password":"root","dbname":"file_ledger","ssl":"disable"}}`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("写测试配置失败: %v", err)
	}
	store, err := config.Load(path)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	mux := http.NewServeMux()
	api.RegisterConfigRoutes(mux, store)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	putConfig(t, ts, `{"port":19000}`, http.StatusOK)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读配置失败: %v", err)
	}
	for _, want := range []string{`"future_flag"`, `"ssl"`, `"port": 19000`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("配置文件丢了 %s:\n%s", want, raw)
		}
	}
}

// TestConfigConcurrent 并发读写同一份配置：不 panic、不写出坏文件
func TestConfigConcurrent(t *testing.T) {
	ts, path := setupConfig(t)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			port := 20000 + n
			body := strings.NewReader(`{"port":` + strconv.Itoa(port) + `}`)
			req, _ := http.NewRequest("PUT", ts.URL+"/api/config", body)
			req.Header.Set("Content-Type", "application/json")
			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
			}
			if resp, err := http.Get(ts.URL + "/api/config"); err == nil {
				resp.Body.Close()
			}
		}(i)
	}
	wg.Wait()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读配置失败: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("并发写后 config.json 不是合法 JSON: %v\n%s", err, raw)
	}
}
