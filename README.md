# 快速密码输入

## 简介
单文件 Windows GUI 工具，Go + Win32 syscall，无外部依赖。启动不弹 cmd 黑框。

## 文件
- `快速密码输入.exe` — 主程序
- `复制粘贴账号.json` — 账号条目（JSON 数组），每条字段：`text` 正文、`note` 备注、`f1`、`f2`
- `settings.json` — 窗口位置 + 热键 + 速度 + 上次选中的条目
- `icon.webp` / `mkicon.ps1` — 图标源文件和注入脚本

旧版每行一条的 `复制粘贴账号.txt` 首次启动会自动迁移成 json，旧 txt 原样保留。

`复制粘贴账号.json` 格式：
```json
[
  {
    "text": "账号1----密码1",
    "note": "公司邮箱",
    "f1": "要输出的内容1",
    "f2": "要输出的内容2"
  }
]
```

- `text`：正文（`复制` 按钮复制的就是它）
- `note`：备注，可空
- `f1` / `f2`：F1/F2 全局热键要输出的内容，可空
- 列表里的显示格式固定为 `正文----备注`（分隔符不可改）

## 行为
- 列表选中 → 下面 F1输出/F2输出 两个只读框显示当前条目的 f1/f2
- **新增 / 修改**：弹窗编辑 正文、备注、F1、F2 四个字段，保存后立刻写回 json
- **删除**：弹确认框（默认焦点在「取消」），确认后删除并写回
- 外部改 json → 0.4s 内自动刷新列表
- F1 / F2 全局热键 → 把当前选中条目的 f1 / f2 用 `SendInput(UNICODE)` 打进当前焦点窗口（中英文都行，不碰剪贴板）
- **复制** 按钮 → 复制选中条目的正文（不含备注），结果写在状态行
- 模拟输出速度是输入框，单位毫秒/字符，非法值按 10 处理
- 数据文件为空时状态行提示「点新增添加一条」
- 关窗时把窗口位置、热键、速度、**选中的条目下标**写回 `settings.json`，下次打开恢复

## 自动更新
- 启动时静默查一次 GitHub Releases（`api.github.com/repos/BeYourDreams/fastpwd/releases/latest`），版本比本地新就自动下载 `快速密码输入.exe`
- 换文件顺序：删掉目录里遗留的 `*.exe.bak*` → 当前 exe 改名 `快速密码输入.exe.bak` → 下载文件改成原名 → 拉起新版本并退出（旧 bak 留着可手动回滚）
- 下载内容小于 100KB 视为异常（多半是 404 页面），直接丢弃不换；改名成功但占位失败会自动滚回原名
- 只有构建时注入了版本号（`-X main.version=v1.2.3`）才会自动更新，本地 `dev` 版不自动跑；点「检查更新」按钮可强制检查+替换
- 更新失败只在状态行提示，不影响正在运行的程序

## 发布
推 tag（`v*`）触发 `.github/workflows/release.yml`：`go test` → 构建（带版本号）→ 注入图标 → 发 Release（附件 `快速密码输入.exe`）。也可以手动 workflow_dispatch，只出 artifact 不发 Release。

## 编译
```
go build -ldflags="-H windowsgui -X main.version=v1.0.0" -o 快速密码输入.exe .
powershell -ExecutionPolicy Bypass -File mkicon.ps1   # 可选：注入 exe 图标
```
`-H windowsgui` 必须保留，否则启动带 cmd 黑框。图标是构建后注入的（Go 无资源编译器），重新 build 后需要再跑一次 `mkicon.ps1`；它从 `icon.webp` 生成 `app.ico`（缓存 `_icon512.png`），用 Edge 无头模式解码 webp，再用 `UpdateResource` 写进 exe。

## 自检
```
go test ./...
```
