# 仓库约定（Agent.md）

## 文件行数上限

- 仓库内**每个代码文件和 Markdown 文件均不得超过 300 行**（含 `Agent.md`、`AGENTS.md`、`README.md`、`doc/*.md`、Go / Vue / TS / JS / CSS / SQL、构建脚本、测试以及拆分出的模块；空行、注释均计入）。
- 超出时**按职责拆分**，不得靠删注释、删空行或把多行挤成一行来凑数。
- **门面保留原公开名**：原路径文件保留为门面并维持原公开函数、类型、常量、变量与行为不变。Go 拆成同目录同包的兄弟文件（不能拆进子包后引用父包未导出符号）；Vue / TS 拆成组件与 composable；CLI 入口、子命令、参数、路由、导入路径与对外行为均不变，外部调用方和自测无需改导入。
- 依赖锁文件与构建产物（如 `web/package-lock.json`、`web/dist/`、`.git/`）不属于代码或 Markdown 源文件，不纳入行数上限；手写脚本与配置（如 `build.ps1`、`.github/workflows/*.yml`）纳入。

## 拆分后的收尾

- 同步更新 `AGENTS.md`、`README.md` 与 `doc/03-架构设计.md`、`doc/05-进度.md` 中涉及目录结构、模块职责与自测的描述。
- 跑通 `AGENTS.md` 第 5 节的验证门槛（`go build ./...`、`go vet ./...`、`go test ./...`、`gofmt` 干净、`cd web && npm run build`），并确认所有代码 / Markdown 文件都不超过 300 行。

## 自检命令

在仓库根目录执行（只统计代码与 Markdown，忽略 `.git`、`node_modules`、`web/dist`、依赖锁文件与缓存）：

```bash
python -c "
import os
exts = ('.go', '.md', '.vue', '.ts', '.tsx', '.js', '.mjs', '.cjs', '.css', '.scss', '.sql', '.ps1', '.sh', '.bash', '.yml', '.yaml')
skip = {'.git', 'node_modules', 'dist', 'tmp', '__pycache__'}
bad = []
for root, dirs, files in os.walk('.'):
    dirs[:] = [d for d in dirs if d not in skip]
    for f in files:
        if not f.lower().endswith(exts):
            continue
        p = os.path.join(root, f)
        with open(p, encoding='utf-8', errors='replace') as fh:
            n = sum(1 for _ in fh)
        if n > 300:
            bad.append((p, n))
print('超 300 行:', bad or '无')
raise SystemExit(1 if bad else 0)
"
```
