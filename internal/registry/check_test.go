package registry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"file-ledger/internal/fsx"
)

// fakeCheckStore 内存版 CheckStore：记录每次 UpdateCheck 的入参，供断言持久化结果
type fakeCheckStore struct {
	mu      sync.Mutex
	entries []Entry
	updates []checkUpdate
	getErr  error
	listErr error
}

type checkUpdate struct {
	id        string
	status    string
	checks    []PathCheck
	checkedAt time.Time
}

func (f *fakeCheckStore) ListForCheck(_ context.Context) ([]Entry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	// 与真库同口径：只返回带路径的条目
	out := make([]Entry, 0, len(f.entries))
	for _, e := range f.entries {
		if len(e.Paths) > 0 {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeCheckStore) Get(_ context.Context, id string) (*Entry, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	for i := range f.entries {
		if f.entries[i].ID == id {
			cp := f.entries[i]
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeCheckStore) UpdateCheck(_ context.Context, id, status string, checks []PathCheck, checkedAt time.Time) (*Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, checkUpdate{id: id, status: status, checks: checks, checkedAt: checkedAt})
	for i := range f.entries {
		if f.entries[i].ID == id {
			f.entries[i].CheckStatus = status
			f.entries[i].PathChecks = checks
			f.entries[i].CheckedAt = checkedAt.UTC().Format(time.RFC3339)
			cp := f.entries[i]
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func TestDriveOfPath(t *testing.T) {
	cases := map[string]string{
		`D:\docs`:     "D:",
		`z:/games`:    "Z:",
		`d:`:          "D:",
		`ali:game`:    "",
		`\\srv\share`: "",
		``:            "",
	}
	for in, want := range cases {
		if got := driveOfPath(in); got != want {
			t.Errorf("driveOfPath(%q) = %q, 期望 %q", in, got, want)
		}
	}
}

func TestEvaluatePaths(t *testing.T) {
	drives := map[string]fsx.DriveStatus{
		"C:": {Drive: "C:", Online: true},
		"Z:": {Drive: "Z:", Online: false, Reason: fsx.ReasonOffline},
	}
	stat := func(p string) error {
		switch p {
		case `C:\ok`:
			return nil
		case `C:\gone`:
			return os.ErrNotExist
		case `C:\denied`:
			return fmt.Errorf("stat 失败: %w", os.ErrPermission)
		case `C:\slow`:
			return errStatTimeout
		case `Z:\offline-file`:
			t.Errorf("离线盘路径不应调用 stat: %s", p)
			return nil
		default:
			return os.ErrNotExist
		}
	}
	paths := []Path{
		{Type: "local", Path: `C:\ok`},
		{Type: "local", Path: `C:\gone`},
		{Type: "local", Path: `C:\denied`},
		{Type: "local", Path: `C:\slow`},
		{Type: "mount", Path: `Z:\offline-file`},
		{Type: "virtual", Path: `C:\virtual-ignored`},
	}
	got := evaluatePaths(paths, drives, stat)
	want := []PathCheck{
		{Type: "local", Path: `C:\ok`, Status: PathStatusOK},
		{Type: "local", Path: `C:\gone`, Status: PathStatusMissing, Reason: "路径不存在"},
		{Type: "local", Path: `C:\denied`, Status: PathStatusError, Reason: "无权限访问"},
		{Type: "local", Path: `C:\slow`, Status: PathStatusOffline, Reason: fsx.ReasonTimeout},
		{Type: "mount", Path: `Z:\offline-file`, Status: PathStatusOffline, Reason: fsx.ReasonOffline},
		{Type: "virtual", Path: `C:\virtual-ignored`, Status: PathStatusUnverified, Reason: ReasonVirtual},
	}
	if len(got) != len(want) {
		t.Fatalf("结果条数 = %d, 期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %+v, 期望 %+v", i, got[i], want[i])
		}
	}
}

func TestEvaluatePathsDriveUnknownNotSkewed(t *testing.T) {
	// drives 里没有的盘符（如 UNC 或未探测到的盘符）按 stat 结果判定，不误判离线
	got := evaluatePaths([]Path{{Type: "local", Path: `Q:\x`}}, map[string]fsx.DriveStatus{},
		func(string) error { return nil })
	if len(got) != 1 || got[0].Status != PathStatusOK {
		t.Fatalf("结果 = %+v, 期望 ok", got)
	}
}

func TestAggregateChecks(t *testing.T) {
	cases := []struct {
		name   string
		checks []PathCheck
		want   string
	}{
		{"空", nil, ""},
		{"全存在", []PathCheck{{Status: PathStatusOK}, {Status: PathStatusOK}}, CheckStatusOK},
		{"部分缺失", []PathCheck{{Status: PathStatusOK}, {Status: PathStatusMissing}}, CheckStatusPartial},
		{"部分离线", []PathCheck{{Status: PathStatusOK}, {Status: PathStatusOffline}}, CheckStatusPartial},
		{"全缺失", []PathCheck{{Status: PathStatusMissing}}, CheckStatusMissing},
		{"全离线", []PathCheck{{Status: PathStatusOffline}, {Status: PathStatusOffline}}, CheckStatusOffline},
		{"离线加缺失算缺失", []PathCheck{{Status: PathStatusOffline}, {Status: PathStatusMissing}}, CheckStatusMissing},
		{"访问异常算缺失", []PathCheck{{Status: PathStatusOK}, {Status: PathStatusError}}, CheckStatusPartial},
		{"只有虚拟路径", []PathCheck{{Status: PathStatusUnverified}}, CheckStatusUnverified},
		{"存在加虚拟路径算正常", []PathCheck{{Status: PathStatusOK}, {Status: PathStatusUnverified}}, CheckStatusOK},
		{"缺失加虚拟路径算缺失", []PathCheck{{Status: PathStatusMissing}, {Status: PathStatusUnverified}}, CheckStatusMissing},
		{"离线加虚拟路径算离线", []PathCheck{{Status: PathStatusOffline}, {Status: PathStatusUnverified}}, CheckStatusOffline},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := aggregateChecks(c.checks); got != c.want {
				t.Fatalf("aggregateChecks = %q, 期望 %q", got, c.want)
			}
		})
	}
}

func TestCheckerCheckAll(t *testing.T) {
	store := &fakeCheckStore{entries: []Entry{
		{ID: "e1", Alias: "正常", CheckStatus: "old", PathChecks: []PathCheck{{Status: "old"}}, Paths: []Path{
			{Type: "local", Path: `C:\ok`},
			{Type: "virtual", Path: `ali:ok`},
		}},
		{ID: "e2", Alias: "缺失", Paths: []Path{{Type: "local", Path: `C:\gone`}}},
		{ID: "e3", Alias: "纯虚拟", Paths: []Path{{Type: "virtual", Path: `ali:only`}}},
		{ID: "e4", Alias: "纯分类文件夹", IsDir: true},
	}}
	c := NewChecker(store)
	c.stat = func(p string) error {
		if p == `C:\ok` {
			return nil
		}
		return os.ErrNotExist
	}
	c.probeDrives = func(_ context.Context, drives []string) []fsx.DriveStatus {
		out := make([]fsx.DriveStatus, len(drives))
		for i, d := range drives {
			out[i] = fsx.DriveStatus{Drive: d, Online: true}
		}
		return out
	}

	summary, err := c.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll 失败: %v", err)
	}
	if summary.Checked != 3 || summary.OK != 1 || summary.Missing != 1 || summary.Unverified != 1 ||
		summary.Partial != 0 || summary.Offline != 0 {
		t.Fatalf("汇总 = %+v, 期望 checked=3 ok=1 missing=1 unverified=1", summary)
	}
	if _, err := time.Parse(time.RFC3339, summary.CheckedAt); err != nil {
		t.Fatalf("CheckedAt 不是 RFC3339: %q (%v)", summary.CheckedAt, err)
	}
	if len(store.updates) != 3 {
		t.Fatalf("UpdateCheck 调用次数 = %d, 期望 3（纯分类文件夹不巡检）", len(store.updates))
	}
	wantStatus := map[string]string{"e1": CheckStatusOK, "e2": CheckStatusMissing, "e3": CheckStatusUnverified}
	for _, u := range store.updates {
		if wantStatus[u.id] != u.status {
			t.Errorf("%s 状态 = %q, 期望 %q", u.id, u.status, wantStatus[u.id])
		}
		if len(u.checks) == 0 {
			t.Errorf("%s 缺少逐路径结果", u.id)
		}
		if u.checkedAt.IsZero() {
			t.Errorf("%s checkedAt 为空", u.id)
		}
	}
	// 巡检结果要真的写回条目（旧状态被新结果覆盖）
	for _, e := range store.entries {
		if e.ID == "e1" && e.CheckStatus != CheckStatusOK {
			t.Errorf("e1 旧状态未覆盖: %q", e.CheckStatus)
		}
		if e.ID == "e4" && e.CheckStatus != "" {
			t.Errorf("纯分类文件夹不应被巡检写入: %q", e.CheckStatus)
		}
	}
}

func TestCheckerCheckAllListError(t *testing.T) {
	boom := errors.New("查询失败")
	c := NewChecker(&fakeCheckStore{listErr: boom})
	if _, err := c.CheckAll(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("错误 = %v, 期望包装 %v", err, boom)
	}
}

func TestCheckerCheckEntry(t *testing.T) {
	store := &fakeCheckStore{entries: []Entry{
		{ID: "e1", Alias: "正常", Paths: []Path{{Type: "local", Path: `C:\ok`}}},
		{ID: "e2", Alias: "空路径文件夹", IsDir: true},
	}}
	c := NewChecker(store)
	c.stat = func(string) error { return nil }
	c.probeDrives = func(_ context.Context, drives []string) []fsx.DriveStatus {
		out := make([]fsx.DriveStatus, len(drives))
		for i, d := range drives {
			out[i] = fsx.DriveStatus{Drive: d, Online: true}
		}
		return out
	}

	updated, err := c.CheckEntry(context.Background(), "e1")
	if err != nil {
		t.Fatalf("CheckEntry 失败: %v", err)
	}
	if updated.CheckStatus != CheckStatusOK || len(updated.PathChecks) != 1 || updated.CheckedAt == "" {
		t.Fatalf("返回条目巡检字段异常: %+v", updated)
	}
	if len(store.updates) != 1 {
		t.Fatalf("UpdateCheck 调用次数 = %d, 期望 1", len(store.updates))
	}

	// 无路径条目原样返回，不写库
	noPath, err := c.CheckEntry(context.Background(), "e2")
	if err != nil {
		t.Fatalf("无路径条目 CheckEntry 失败: %v", err)
	}
	if noPath.CheckStatus != "" || len(store.updates) != 1 {
		t.Fatalf("无路径条目不应写库: entry=%+v updates=%d", noPath, len(store.updates))
	}

	if _, err := c.CheckEntry(context.Background(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("不存在条目错误 = %v, 期望 ErrNotFound", err)
	}
}
