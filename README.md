# 快速密码输入

## 简介
单文件 Windows GUI 工具，Go + Win32 syscall，无外部依赖。启动不弹 cmd 黑框。

## 文件
- `快速密码输入.exe` — 主程序
- `复制粘贴账号.txt` — 账号条目，每行一条（程序里改 → 立刻回写这个文件；外部改 → 0.4s 内自动刷新）
- `settings.json` — 唯一配置：窗口位置 + 热键文本 + 速度 + 分隔符（旧的 `热键配置.INI`/`窗口位置.INI` 已废弃）
- `icon.webp` / `mkicon.ps1` — 图标源文件和注入脚本

数据文件每行格式：`主内容----备注`（分隔符可在界面改）。备注是可选的，没有分隔符就整行都是主内容；有多个分隔符时按**最后一个**切分，所以 `账号----密码----公司邮箱` 的正文是 `账号----密码`。

```json
{
  "x": 156, "y": 156, "w": 640, "h": 458,
  "show": "Ctrl+Alt+P",
  "f": ["账号1", "密码1", "", ""],
  "speed": 10,
  "sep": "----"
}
```

- `show`：唤出窗口的全局热键；`f[0..3]` 对应 F1–F4 的文本（F3/F4 的内容留空即可，它们只做复制/粘贴）；`speed`：毫秒/字符；`sep`：正文与备注的分隔符

## 行为
- 列表选中 → 上面输入框显示正文，下面「备注」框显示备注
- 在输入框/备注框里改 → 马上写回 `复制粘贴账号.txt`，底部状态行显示「已回写 …」；换行会被压成空格，避免把一行拆成两行
- F1 / F2 → 把对应文本用 `SendInput(UNICODE)` 打进当前焦点窗口（中英文都行，不碰剪贴板），同时在输入框逐字回显
- F3 → 复制选中条目的正文（不含备注），F4 → 粘贴剪贴板（Ctrl+V）。F5/F6 已释放，不再占用
- **复制** 按钮等同 F3；结果写在状态行，输入框内容不会被覆盖
- 数据文件为空时输入框给出提示，不会一片空白
- 关窗时把窗口位置、热键、速度、分隔符写回 `settings.json`

## 自动更新
- 启动时静默查一次 GitHub Releases（`api.github.com/repos/BeYourDreams/fastpwd/releases/latest`），版本比本地新就自动下载 `快速密码输入.exe`
- 换文件顺序：删掉目录里遗留的 `*.exe.bak*` → 当前 exe 改名 `快速密码输入.exe.bak` → 下载文件改成原名 → 拉起新版本并退出（旧 bak 留着可手动回滚）
- 下载内容小于 100KB 视为异常（多半是 404 页面），直接丢弃不换；改名成功但占位失败会自动滚回原名
- 只有构建时注入了版本号（`-X main.version=v1.2.3`）才会自动更新，本地 `dev` 版不自动跑；点「检查更新」按钮可强制检查+替换
- 更新失败只在状态行提示，不影响正在运行的程序

## 发布
推 tag（`v*`）触发 `.github/workflows/release.yml`：`go test` → 交叉构建（带版本号）→ 注入图标 → 发 Release（附件 `快速密码输入.exe`）。也可以手动 workflow_dispatch，只出 artifact 不发 Release。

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
