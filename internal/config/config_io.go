package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// knownTop / knownDB 本程序认识的字段；保存时其余字段原样保留，不丢用户手写的扩展项。
var (
	knownTop = map[string]struct{}{
		"host": {}, "port": {}, "default_drive": {}, "thumb_cache": {}, "database": {},
	}
	knownDB = map[string]struct{}{
		"host": {}, "port": {}, "user": {}, "password": {}, "dbname": {},
	}
)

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
