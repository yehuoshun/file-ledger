package registry

import (
	"errors"
	"os"
	"sync"

	"file-ledger/internal/fsx"
)

// evaluatePaths 计算一组路径的巡检结果；drives 是盘符在线状态，stat 是路径存在性探测
func evaluatePaths(paths []Path, drives map[string]fsx.DriveStatus, stat func(string) error) []PathCheck {
	out := make([]PathCheck, len(paths))
	var wg sync.WaitGroup
	for i, p := range paths {
		wg.Add(1)
		go func(i int, p Path) {
			defer wg.Done()
			pc := PathCheck{Type: p.Type, Path: p.Path}
			if p.Type == "virtual" {
				pc.Status = PathStatusUnverified
				pc.Reason = ReasonVirtual
				out[i] = pc
				return
			}
			if d := driveOfPath(p.Path); d != "" {
				if st, ok := drives[d]; ok && !st.Online {
					pc.Status = PathStatusOffline
					pc.Reason = st.Reason
					if pc.Reason == "" {
						pc.Reason = fsx.ReasonOffline
					}
					out[i] = pc
					return
				}
			}
			pc.Status, pc.Reason = classifyStatError(stat(p.Path))
			out[i] = pc
		}(i, p)
	}
	wg.Wait()
	return out
}

// classifyStatError 把 os.Stat 错误归为路径巡检状态
func classifyStatError(err error) (status, reason string) {
	switch {
	case err == nil:
		return PathStatusOK, ""
	case errors.Is(err, errStatTimeout):
		return PathStatusOffline, fsx.ReasonTimeout
	case errors.Is(err, os.ErrNotExist):
		return PathStatusMissing, "路径不存在"
	case errors.Is(err, os.ErrPermission):
		return PathStatusError, "无权限访问"
	default:
		return PathStatusError, "无法访问: " + err.Error()
	}
}

// aggregateChecks 由单路径结果汇总条目状态：忽略虚拟路径的 unverified；
// 全部可核对路径存在=ok；部分存在=partial；全离线=offline；其余（缺失/异常）=missing。
func aggregateChecks(checks []PathCheck) string {
	if len(checks) == 0 {
		return ""
	}
	var ok, offline, verifiable int
	for _, c := range checks {
		switch c.Status {
		case PathStatusOK:
			ok++
			verifiable++
		case PathStatusOffline:
			offline++
			verifiable++
		case PathStatusMissing, PathStatusError:
			verifiable++
		case PathStatusUnverified:
			// 虚拟路径不参与判定
		}
	}
	if verifiable == 0 {
		return CheckStatusUnverified
	}
	if ok == verifiable {
		return CheckStatusOK
	}
	if ok > 0 {
		return CheckStatusPartial
	}
	if offline == verifiable {
		return CheckStatusOffline
	}
	return CheckStatusMissing
}
