package config

import (
	"regexp"
	"strings"
)

// drivePattern 挂载盘符形如 Z:（单个字母 + 冒号）
var drivePattern = regexp.MustCompile(`^[A-Za-z]:$`)

// applyPatch 校验部分更新并合并到现有配置；失败返回 *ValidationError。
func applyPatch(cfg Config, p Patch) (Config, error) {
	next := cfg
	if p.Port != nil {
		if *p.Port < 1 || *p.Port > 65535 {
			return Config{}, invalid("端口需在 1..65535 之间")
		}
		next.Port = *p.Port
	}
	if p.DefaultDrive != nil {
		drive := strings.ToUpper(strings.TrimSpace(*p.DefaultDrive))
		if !drivePattern.MatchString(drive) {
			return Config{}, invalid("挂载盘符格式应为 X:（如 Z:）")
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
				return Config{}, invalid("数据库主机不能为空")
			}
			next.Database.Host = host
		}
		if db.Port != nil {
			if *db.Port < 1 || *db.Port > 65535 {
				return Config{}, invalid("数据库端口需在 1..65535 之间")
			}
			next.Database.Port = *db.Port
		}
		if db.User != nil {
			user := strings.TrimSpace(*db.User)
			if user == "" {
				return Config{}, invalid("数据库用户名不能为空")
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
				return Config{}, invalid("数据库名不能为空")
			}
			next.Database.DBName = name
		}
	}
	return next, nil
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
