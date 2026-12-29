// file-ledger 入口
// 步骤1-2：HTTP 服务 :18765 + 台账 CRUD（PostgreSQL 存储）+ config.json 自动生成

package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"file-ledger/internal/api"
	"file-ledger/internal/config"
	"file-ledger/internal/db"
	"file-ledger/internal/logx"
	"file-ledger/internal/registry"
	"file-ledger/internal/tag"
)

//go:embed web/dist
var webFS embed.FS

func main() {
	if exe, err := os.Executable(); err == nil {
		_ = os.Chdir(filepath.Dir(exe))
	}

	cfgStore, err := config.Load("config.json")
	if err != nil {
		log.Fatal(err)
	}
	cfg := cfgStore.Get()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. 确保数据库存在（连 admin 库检查/创建）
	adminConn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=postgres sslmode=disable",
		cfg.Database.Host, cfg.Database.Port, cfg.Database.User, cfg.Database.Password)
	if err := db.EnsureDatabase(ctx, adminConn, cfg.Database.DBName); err != nil {
		log.Fatalf("数据库初始化失败: %v\n请确认 PostgreSQL 已启动且 config.json 的 database 段正确", err)
	}

	// 2. 连接业务库 + 初始化表结构（幂等）
	rawConn, err := pgx.Connect(ctx, cfg.Database.ConnString())
	if err != nil {
		log.Fatalf("连接数据库 %s 失败: %v", cfg.Database.DBName, err)
	}
	defer db.Close("main", ctx, rawConn)
	if err := db.EnsureSchema(ctx, rawConn); err != nil {
		log.Fatalf("表结构初始化失败: %v", err)
	}
	logx.New("main").Info("database.ready", "dbname", cfg.Database.DBName)

	// pgx.Conn 不支持并发：包一层互斥，多个请求排队用同一条连接（详见 internal/db/conn.go）
	conn := db.Wrap(rawConn)

	// 3. 挂路由
	store := registry.NewStore(conn)
	tagStore := tag.NewStore(conn)
	mux := http.NewServeMux()
	api.RegisterTagRoutes(mux, tagStore)                     // 标签字典（由数据库管理）
	api.RegisterRegistryRoutes(mux, store, tagStore)         // 条目保存时自动登记标签
	api.RegisterCheckRoutes(mux, registry.NewChecker(store)) // 路径巡检：只读核对台账路径是否还在
	api.RegisterFSRoutes(mux)                                // 步骤4 目录浏览（只读）
	api.RegisterConfigRoutes(mux, cfgStore)                  // 设置页：配置读取/保存（GET/PUT /api/config）
	mux.Handle("/", SPAHandler())

	// 请求日志中间件（只记 /api/*）
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	logx.New("main").Info("server.start", "addr", addr, "db", cfg.Database.DBName,
		"db_host", cfg.Database.Host, "db_port", cfg.Database.Port)

	if err := http.ListenAndServe(addr, api.WithLogging(mux)); err != nil {
		log.Fatal(err)
	}
}

// SPAHandler 服务内嵌前端：命中文件返回文件，否则回退 index.html（history 路由刷新），/api/* 未命中返回 404。
// 导出以便 internal/test 黑盒测试。
func SPAHandler() http.Handler {
	distFS, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		log.Fatalf("内嵌前端读取失败: %v", err)
	}
	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if strings.HasPrefix(p, "api/") {
			writeNotFound(w)
			return
		}
		if _, err := fs.Stat(distFS, p); err != nil {
			r.URL.Path = "/" // SPA fallback：history 路由刷新不 404
		}
		fileServer.ServeHTTP(w, r)
	})
}

func writeNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":"接口不存在"}`))
}
