// Package config 运行配置：config.json 的模型、并发安全读写与部分更新。
//
// 配置文件在 exe 旁（main 启动时 chdir 到 exe 目录），首次运行自动生成默认配置；
// 运行期通过 GET/PUT /api/config 读取与修改（internal/api/config.go）。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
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

	next, err := applyPatch(s.cfg, p)
	if err != nil {
		return ApplyResult{}, err
	}

	prev := s.cfg
	s.cfg = next
	if err := s.saveLocked(); err != nil {
		s.cfg = prev
		return ApplyResult{}, err
	}
	return ApplyResult{Config: next, RestartRequired: restartFields(prev, next)}, nil
}
