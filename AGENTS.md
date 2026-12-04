# AGENTS.md - fastpwd

## 项目规则
- 单文件 Win32 GUI（`main.go`），仅用 Go stdlib + syscall，**不加外部依赖**。
- 保持简单：功能优先于抽象，不做未要求的配置/框架。
- 改动后必须 `go build -ldflags="-H windowsgui" -o 快速密码输入.exe .` 编译通过（不带 `-H windowsgui` 启动会带 cmd 黑框）。
- 提交信息用中文或英文均可，保持简洁；不要提交 exe、INI、账号txt等本地数据（见 `.gitignore`）。
- UI 文本保持中文；文件编码兼容 UTF-8 BOM / UTF-8 / ACP。
