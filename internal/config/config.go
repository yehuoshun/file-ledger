// Package config 运行配置：config.json 的模型、并发安全读写与部分更新。
//
// 配置文件在 exe 旁（main 启动时 chdir 到 exe 目录），首次运行自动生成默认配置；
// 运行期通过 GET/PUT /api/config 读取与修改（internal/api/config.go）。
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Database 数据库连接配置（本机 PgSQL）
type Database struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	DBName   string `json:"dbname"`
}

// ConnString 拼接 pgx 连接串
func (d Database) ConnString() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		d.Host, d.Port, d.User, d.Password, d.DBName)
}

// Config 运行配置（字段与 config.json 一一对应）
type Config struct {
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	DefaultDrive string   `json:"default_drive"`
	ThumbCache   string   `json:"thumb_cache"`
	Database     Database `json:"database"`
}

// Default 默认配置（config.json 不存在时写入的内容）
func Default() Config {
	return Config{
		Host:         "127.0.0.1",
		Port:         18765,
		DefaultDrive: "Z:",
		ThumbCache:   "data/thumbs",
		Database: Database{
			Host:     "127.0.0.1",
			Port:     5432,
			User:     "postgres",
			Password: "root",
			DBName:   "file_ledger",
		},
	}
}

// drivePattern 挂载盘符形如 Z:（单个字母 + 冒号）
var drivePattern = regexp.MustCompile(`^[A-Za-z]:$`)

// knownTop / knownDB 本程序认识的字段；保存时其余字段原样保留，不丢用户手写的扩展项。
var (
	knownTop = map[string]struct{}{
		"host": {}, "port": {}, "default_drive": {}, "thumb_cache": {}, "database": {},
	}
	knownDB = map[string]struct{}{
		"host": {}, "port": {}, "user": {}, "password": {}, "dbname": {},
	}
)

// Store config.json 的并发安全读写：单机多请求同时读写时串行化。
type Store struct {
	mu      sync.RWMutex
	path    string
	cfg     Config
	extra   map[string]json.RawMessage // 顶层未知字段
	extraDB map[string]json.RawMessage // database 段未知字段
}

// Load 读取配置文件；不存在时写入默认配置并返回。
func Load(path string) (*Store, error) {
	s := &Store{
		path:    path,
		cfg:     Default(),
		extra:   map[string]json.RawMessage{},
		extraDB: map[string]json.RawMessage{},
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("读配置失败: %w", err)
		}
		if err := s.saveLocked(); err != nil {
			return nil, fmt.Errorf("写默认配置失败: %w", err)
		}
		return s, nil
	}
	if err := s.decode(data); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	return s, nil
}

// Get 当前配置的快照
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Patch 部分更新请求：指针为 nil = 不改该字段。
type Patch struct {
	Port         *int           `json:"port"`
	DefaultDrive *string        `json:"default_drive"`
	ThumbCache   *string        `json:"thumb_cache"`
	Database     *DatabasePatch `json:"database"`
}

// DatabasePatch database 段部分更新；password 为 nil 或空串 = 不改。
type DatabasePatch struct {
	Host     *string `json:"host"`
	Port     *int    `json:"port"`
	User     *string `json:"user"`
	Password *string `json:"password"`
	DBName   *string `json:"dbname"`
}

// ValidationError 配置值不合法（HTTP 层据此返回 400）。
type ValidationError struct {
	Msg string
}

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// ApplyResult 一次保存的结果：更新后的配置 + 本次真正改动了哪些「重启才生效」的字段（port / database）。
type ApplyResult struct {
	Config
	// RestartRequired 本次 patch 实际改到的启动期字段（只列改了的，没改就是空）
	RestartRequired []string
}

// Apply 校验并应用部分更新，成功后落盘并返回结果；
// 校验失败返回 *ValidationError，内存与文件都不变。
func (s *Store) Apply(p Patch) (ApplyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.cfg
	if p.Port != nil {
		if *p.Port < 1 || *p.Port > 65535 {
			return ApplyResult{}, invalid("端口需在 1..65535 之间")
		}
		next.Port = *p.Port
	}
	if p.DefaultDrive != nil {
		drive := strings.ToUpper(strings.TrimSpace(*p.DefaultDrive))
		if !drivePattern.MatchString(drive) {
			return ApplyResult{}, invalid("挂载盘符格式应为 X:（如 Z:）")
		}
		next.DefaultDrive = drive
	}
	if p.ThumbCache != nil {
		next.ThumbCache = strings.TrimSpace(*p.ThumbCache)
	}
	if db := p.Database; db != nil {
		if db.Host != nil {
			host := strings.TrimSpace(*db.Host)
			if host == "" {
				return ApplyResult{}, invalid("数据库主机不能为空")
			}
			next.Database.Host = host
		}
		if db.Port != nil {
			if *db.Port < 1 || *db.Port > 65535 {
				return ApplyResult{}, invalid("数据库端口需在 1..65535 之间")
			}
			next.Database.Port = *db.Port
		}
		if db.User != nil {
			user := strings.TrimSpace(*db.User)
			if user == "" {
				return ApplyResult{}, invalid("数据库用户名不能为空")
			}
			next.Database.User = user
		}
		// 密码不 trim：空串 = 保持原密码（GET 也永远不回显密码）
		if db.Password != nil && *db.Password != "" {
			next.Database.Password = *db.Password
		}
		if db.DBName != nil {
			name := strings.TrimSpace(*db.DBName)
			if name == "" {
				return ApplyResult{}, invalid("数据库名不能为空")
			}
			next.Database.DBName = name
		}
	}

	prev := s.cfg
	s.cfg = next
	if err := s.saveLocked(); err != nil {
		s.cfg = prev
		return ApplyResult{}, err
	}
	return ApplyResult{Config: next, RestartRequired: restartFields(prev, next)}, nil
}

// restartFields 比较保存前后，列出本次真正改动、且只在启动期读取的字段：
// port（监听端口）与 database（连接串在启动时拼好）。
// default_drive / thumb_cache 下一个请求就用新值，不需要重启，不进这个列表。
func restartFields(before, after Config) []string {
	out := make([]string, 0, 2)
	if before.Port != after.Port {
		out = append(out, "port")
	}
	if before.Database != after.Database {
		out = append(out, "database")
	}
	return out
}

// decode 解析文件内容：已知字段盖在默认值上（缺字段走默认），未知字段记下来等保存时写回。
// 容忍 UTF-8 BOM（Windows 记事本等编辑器可能带 BOM 保存）。
func (s *Store) decode(data []byte) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return err
	}
	extra := make(map[string]json.RawMessage)
	extraDB := make(map[string]json.RawMessage)
	for k, v := range top {
		if _, known := knownTop[k]; !known {
			extra[k] = v
		}
	}
	if raw, ok := top["database"]; ok {
		var db map[string]json.RawMessage
		if err := json.Unmarshal(raw, &db); err == nil {
			for k, v := range db {
				if _, known := knownDB[k]; !known {
					extraDB[k] = v
				}
			}
		}
	}
	s.cfg, s.extra, s.extraDB = cfg, extra, extraDB
	return nil
}

// saveLocked 把当前配置写回文件（调用方已持锁）：
// 未知字段原样保留，同目录临时文件 + rename 原子替换，避免写出半截文件。
func (s *Store) saveLocked() error {
	top := make(map[string]json.RawMessage, len(s.extra)+5)
	for k, v := range s.extra {
		top[k] = v
	}
	put := func(m map[string]json.RawMessage, key string, v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		m[key] = raw
		return nil
	}
	for key, v := range map[string]any{
		"host":          s.cfg.Host,
		"port":          s.cfg.Port,
		"default_drive": s.cfg.DefaultDrive,
		"thumb_cache":   s.cfg.ThumbCache,
	} {
		if err := put(top, key, v); err != nil {
			return err
		}
	}
	db := make(map[string]json.RawMessage, len(s.extraDB)+5)
	for k, v := range s.extraDB {
		db[k] = v
	}
	for key, v := range map[string]any{
		"host":     s.cfg.Database.Host,
		"port":     s.cfg.Database.Port,
		"user":     s.cfg.Database.User,
		"password": s.cfg.Database.Password,
		"dbname":   s.cfg.Database.DBName,
	} {
		if err := put(db, key, v); err != nil {
			return err
		}
	}
	if err := put(top, "database", db); err != nil {
		return err
	}

	raw, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".config-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后是空操作
	_ = tmp.Chmod(0o644)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}
