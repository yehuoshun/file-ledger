# file-ledger 文件台账管理工具

Windows 本地工具：像 Windows 资源管理器一样管理你的常用路径——本地目录、挂载盘符、网盘指向统一收录，散乱的文件归拢成树。

## 功能

- **Windows 式文件夹树**：虚拟文件夹（如「游戏」）是系统内逻辑分类容器，把散落在 `D:\games`、`Z:\rpg`、网盘各处的条目归拢管理；文件夹可嵌套，子条目跟随父移动
- **台账条目**：别名 + 多条路径（本地/挂载/网盘指向混合）+ 文件夹/文件 + 大小 + 标签 + 描述
- **路径巡检（防台账漂移）**：工具栏「巡检路径」核对所有条目路径是否还存在（只读检查，不删条目、不动文件）；本地/挂载路径缺失标「缺失/部分缺失」，盘符离线标「离线」，虚拟路径标「未核对」；列表「状态」列显示徽标，悬停看逐路径原因与上次核对时间，点徽标可单条重查；路径改动后旧结论自动清空
- **单 exe**：前端内嵌，双击即用，自动建库建表（PostgreSQL），自动开浏览器（127.0.0.1:18765）
- **标签由数据库管理**：标签字典存 PostgreSQL（名称 + 配色），设置页可新增 / 改名 / 改色 / 删除；保存条目时输入的新标签自动登记进字典，改名与删除会同步到所有条目
- **结构化日志**：控制台输出，每请求带 rid，只看日志可定位 bug

## 技术栈

- 后端：Go（单二进制，Windows 直跑；唯一第三方依赖 pgx/v5）
- 前端：Vue3 + Element Plus（`go:embed` 内嵌）
- 数据：PostgreSQL（默认 `127.0.0.1:5432/file_ledger`，config.json 可配）

## 开发进度

- [x] 仓库初始化与文档归档（见 `doc/`）
- [x] 台账 CRUD（PostgreSQL，自动建库建表 + UUID v7）
- [x] 前端联调（真实 API，mock 已移除）
- [x] 文件夹树（Windows 式层级）
- [x] 单 exe 交付形态（前端 embed）
- [x] 日志系统（logx + rid）
- [x] 目录浏览（步骤 4：台账路径 → 只读抽屉浏览，面包屑 / 进入 / 上级）
- [x] 标签字典后端化（`tag` 表 + `/api/tags` 接口 + 设置页标签管理）
- [x] 配置接口（`GET/PUT /api/config`：读取/保存 config.json，密码不回显，端口与数据库改动提示重启）
- [x] 首页仪表盘（统计卡片 + 最近条目 + 盘符在线状态）
- [x] 虚拟路径复制/定位（步骤 5；2026-12-11 定：默认不跳转，只保留复制）
- [x] 路径巡检（核对台账路径是否存在，结果落库 + 列表状态徽标 + 全量/单条巡检）
- [x] CI（GitHub Actions：后端 gofmt/vet/test/build + PostgreSQL 集成测试，前端 npm build）
- [ ] 图片预览（批次 2）
- [ ] 打磨打包（批次 3）

## 代码约定

- 仓库内每个代码文件和 Markdown 文件均不得超过 300 行；超出时按职责拆分，门面保留原公开名。详见 `AGENTS.md` 第 4 节（含自检命令）。

## 构建

产物不落在仓库目录里（exe 不进项目目录），统一输出到仓库外的构建目录：

```powershell
cd web; npm run build        # 前端构建（dist 入库，单 exe 需要）
cd ..; .\build.ps1           # 编译到 D:\Development\build\file-ledger\file-ledger.exe
```

`build.ps1` 参数：`-OutDir <目录>` 换输出位置，`-WithWeb` 连前端一起构建（等价于先跑 npm run build）。
等价的手工命令（输出位置可按需改）：`go build -o D:\Development\build\file-ledger\file-ledger.exe .`

运行：双击 `D:\Development\build\file-ledger\file-ledger.exe` → 自动建库建表 → 浏览器打开 http://127.0.0.1:18765

配置：exe 旁 `config.json`（端口、挂载盘符、PostgreSQL 连接），首次运行自动生成。

## 测试与 CI

测试统一在 GitHub Actions 运行（`.github/workflows/ci.yml`），推送到任意分支或开 PR 自动触发：

- 后端：`gofmt` 检查、`go vet ./...`、`go test -race -count=1 ./...`、`go build ./...`；CI 起 `postgres:16` 服务并设置 `FILE_LEDGER_TEST_DSN`，运行 `internal/registry/pg_integration_test.go` 验证 schema 幂等迁移与巡检字段读写（本地不设该环境变量时自动跳过）；另有 `windows-latest` job 跑 `go vet`/`go test`/`go build`，覆盖盘符在线探测等 Windows 专属测试（非 Windows 平台跳盘符测试）
- 前端：Node 22、`npm ci`、`npm run build`（`vue-tsc -b && vite build`）

本地只跑构建、不跑测试也可以（`web/dist` 需要入库供 `go:embed`）：`cd web && npm run build`。
