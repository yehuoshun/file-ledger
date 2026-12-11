// Package uuidx UUID 文本工具（registry 与 tag 共用，避免两套判定）。
package uuidx

// IsUUIDText 粗校验 UUID 文本（8-4-4-4-12 带连字符，或 32 位无连字符的十六进制）。
// 路径 id / parent_id 是非空但格式非法的字符串时按「查不到」处理，
// 不把它送进 SQL 触发 22P02（invalid input syntax for type uuid）变成 500。
func IsUUIDText(s string) bool {
	hexOnly := func(c byte) bool {
		return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
	}
	switch len(s) {
	case 36:
		for i := 0; i < len(s); i++ {
			switch i {
			case 8, 13, 18, 23:
				if s[i] != '-' {
					return false
				}
			default:
				if !hexOnly(s[i]) {
					return false
				}
			}
		}
		return true
	case 32:
		for i := 0; i < len(s); i++ {
			if !hexOnly(s[i]) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
