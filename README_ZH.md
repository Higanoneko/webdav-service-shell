# WebDAV Service Shell

[English](README.md) | **中文**

一个纯 Go 编写的 Windows WebDAV 服务工具集，采用 **双 Binary 模式**：

- **WebDAV-Service-Shell**：真正的 Windows 服务（SCM 管理它），把
  [hacdias/webdav](https://github.com/hacdias/webdav/) 的 `webdav.exe` 包装成
  由 SCM（Service Control Manager）管理的标准 Windows 服务。
- **WebDAV-Service-Manager**：管理 Shell 与 WebDAV 程序本地的更新，同时负责
  服务的安装 / 卸载 / 启停，更新支持 GitHub 代理下载。

```text
+-------------------------------------+
| WebDAV-Service-Manager.exe          |
|  install / uninstall / start / stop |
|  status / check / update            |
+------------------+------------------+
                   | SCM (CreateService / Start / Stop)
                   v
+-------------------------------------+
| WebDAV-Service-Shell.exe            |  <- 真正的 Windows Service
+------------------+------------------+
                   | CreateProcess（隐藏控制台）
                   v
+-------------------------------------+
| webdav.exe --config config.yaml     |  <- hacdias/webdav 子进程
+------------------+------------------+
                   | stdout / stderr
                   v
              logs\webdav.log
```

## 目录结构（部署形态）

```text
D:\Tools\Enviroments\webdav\
|-- WebDAV-Service-Manager.exe
|-- WebDAV-Service-Shell.exe
|-- webdav.exe              <- hacdias/webdav 官方二进制
|-- config.yaml             <- hacdias/webdav 配置文件
|-- manager.yaml            <-（可选）Manager 配置
|-- versions.json           <-（自动生成）本地版本记录
|-- updates\                <-（自动生成）更新临时目录
+-- logs\
    +-- webdav.log
```

所有路径都由二进制根据自身 EXE 位置推导（`os.Executable()`），不硬编码、不依赖
服务默认工作目录 `C:\Windows\System32`。

## 获取 webdav.exe（hacdias/webdav）

推荐用 Go 工具链直接安装：

```powershell
go install github.com/hacdias/webdav/v5@latest
```

也可以从 [Releases 页面](https://github.com/hacdias/webdav/releases) 下载
`windows-amd64-webdav.zip`，解压出 `webdav.exe` 放到部署目录。

## 编写 config.yaml（hacdias/webdav 格式）

`config.yaml` 是 hacdias/webdav 自己的配置文件，支持 YAML/JSON/TOML。最小示例：

```yaml
address: 0.0.0.0
port: 6065
directory: D:\Tools\Enviroments\webdav\data
permissions: R
users:
  - username: admin
    password: admin
    permissions: CRUD
log:
  outputs:
    - stdout
    - stderr
```

完整字段说明见 [hacdias/webdav 官方 README](https://github.com/hacdias/webdav/)。

## 编译

```powershell
# 本地开发版（Version 为 dev）
.\build.ps1

# 发布版：注入版本号
.\build.ps1 -Version v0.2.0
# 或设置环境变量
$env:WEBDAV_SERVICE_VERSION = 'v0.2.0'
.\build.ps1
```

产出 `WebDAV-Service-Shell.exe` 与 `WebDAV-Service-Manager.exe`。

## 服务安装 / 卸载

Manager 会自动请求管理员权限（UAC），无需手动“以管理员身份运行”：

```powershell
.\WebDAV-Service-Manager.exe install      # 校验文件 -> 重建服务 -> 配置 Recovery -> 启动
.\WebDAV-Service-Manager.exe uninstall    # 停止 -> 删除服务（含旧版 tiny_webdav_server）
.\WebDAV-Service-Manager.exe status       # 服务状态 + 本地组件版本（无需管理员）
.\WebDAV-Service-Manager.exe start
.\WebDAV-Service-Manager.exe stop
.\WebDAV-Service-Manager.exe restart

# 让 webdav 服务启动时使用指定的 config.yaml（默认是 Shell 同目录下的 config.yaml）
.\WebDAV-Service-Manager.exe install --webdav-config "D:\Tools\Enviroments\webdav\config.yaml"
```

也可以在 `manager.yaml` 里配置（安装时自动生效，命令行 `--webdav-config` 优先）：

```yaml
webdav:
  config: "D:\Tools\Enviroments\webdav\config.yaml"
```

安装时 Manager 会：

- 校验 `WebDAV-Service-Shell.exe`、`webdav.exe` 以及配置文件（默认 `config.yaml`，
  也可用 `--webdav-config` 指定其他路径）存在；
- 若旧服务存在则停止并删除（同时清理旧版 `tiny_webdav_server`）；
- 创建服务：Name `webdav_service_shell`、Display Name `WebDAV Service Shell`、
  Startup Type `Automatic`；
- 默认把 `<webdav.exe 所在目录>\config.yaml` 的**绝对路径**写入 SCM 的 Binary
  Path，服务启动时即 `webdav.exe --config <该路径>`；该路径随实际部署目录动态
  变化，不锁死任何固定目录，且文件不存在时安装会直接报错提示；
- 指定了 `--webdav-config` 或 `manager.yaml` 的 `webdav.config` 时，用对应路径
  替换默认值；
- 配置 SCM Recovery：失败第 1/2/3 次均 60 秒后重启，失败计数 86400 秒后清零；
- 启动服务并等待进入 Running。

## 更新 Shell 与 WebDAV

```powershell
# 只检查，不改动任何文件
.\WebDAV-Service-Manager.exe check

# 更新两个组件（自动提权，停服务 -> 替换 -> 重启服务）
.\WebDAV-Service-Manager.exe update

# 只更新 WebDAV；强制重装；指定版本；指定代理模式
.\WebDAV-Service-Manager.exe update --component webdav
.\WebDAV-Service-Manager.exe update --force
.\WebDAV-Service-Manager.exe update --target v5.14.2
.\WebDAV-Service-Manager.exe update --proxy off
.\WebDAV-Service-Manager.exe update --proxy https://gh-proxy.com/
```

### 更新流程

1. 读取本地版本：优先读 `versions.json` 侧车文件，缺失时执行
   `WebDAV-Service-Shell.exe --version` / `webdav.exe version` 解析；
2. 查询 GitHub Release（`latest` 或 `--target` 指定 tag）；
3. 若本地版本与目标版本一致且未加 `--force`，跳过；
4. 停掉服务（若在运行）；
5. 下载发布资产（支持代理回退），校验大小与 sha256（若 Release 附带
   `checksums` 资产）；
6. 解压出目标 exe，先运行 `--version` 核对版本与 tag 一致；
7. 原子替换：旧文件先移到 `*.old`，新文件就位后删除备份；失败自动回滚；
8. 更新 `versions.json`；
9. 若更新前服务在运行，重新启动服务。

### GitHub 代理下载

`github.mode` 支持三种：

| mode | 行为 |
| --- | --- |
| `off` | 直连 GitHub |
| `auto` | 先直连，失败后依次尝试 `github.proxies` 列表中的代理 |
| `<URL>` | 只使用该代理前缀，如 `https://gh-proxy.com/` |

代理前缀会拼在原始 GitHub URL 前面，例如
`https://gh-proxy.com/https://github.com/hacdias/webdav/releases/download/v5.14.2/windows-amd64-webdav.zip`。
API 请求（查最新 Release）同样走代理，因此完全无法访问 GitHub 时也能更新。

命令行 `--proxy` 可临时覆盖配置；默认值见 [manager.yaml.example](manager.yaml.example)。

## manager.yaml（可选）

不写配置也能运行；只有需要自定义时才创建 `manager.yaml`：

```yaml
baseDir: "D:\\Tools\\Enviroments\\webdav"   # 部署目录
shell:
  repo: "your-name/webdav-service-shell"     # 发布 Shell 的 GitHub 仓库
  asset: "webdav-service-shell-windows-amd64.zip"
  file: "WebDAV-Service-Shell.exe"
webdav:
  repo: "hacdias/webdav"
  asset: "windows-amd64-webdav.zip"
  file: "webdav.exe"
  config: ""                  # 服务启动时 webdav 使用的 config.yaml（默认：<baseDir>/config.yaml）
github:
  mode: "auto"
  proxies:
    - "https://gh-proxy.com/"
    - "https://ghfast.top/"
    - "https://mirror.ghproxy.com/"
```

### 自托管 Shell Release 的资产约定

Shell 更新默认从 `higanoneko/webdav-service-shell` 的 GitHub Release 下载
`webdav-service-shell-windows-amd64.zip`，压缩包内包含
`WebDAV-Service-Shell.exe`。仓库实际地址不同时，在 `manager.yaml` 的
`shell.repo` / `shell.asset` 覆盖即可。建议发布时附带 `*checksums*.txt`
（`<sha256>  <asset-name>` 格式），Manager 会用它校验下载完整性。

仓库自带的 [release 工作流](.github/workflows/release.yml) 会在推送
`master`/`main`（或手动触发）时自动完成：

1. 读取最新的 `v*` 标签并自动 bump patch 生成新标签（如 `v1.0.0` →
   `v1.0.1`），推送到远端；
2. 用该版本号构建两个二进制，打包
   `webdav-service-shell-windows-amd64.zip` /
   `webdav-service-manager-windows-amd64.zip` 并生成 `checksums.txt`，
   创建 GitHub Release；
3. 只保留最新 5 个 Release 与对应 Tag，更旧的 Release 和 Tag 自动删除。

Manager 可直接用该 Release 更新。

> [!NOTE]
> 仅文档变更（`*.md`、`docs/**`、许可证文件）**不会**触发 release 工作流。

## Windows 服务生命周期（Shell 内部）

### 启动

```text
SCM --> WebDAV-Service-Shell.exe --> Boot：校验 webdav.exe/config.yaml --> 打开日志
    --> CreateProcess webdav.exe --> 等待 2s 启动宽限 --> SERVICE_RUNNING
```

任何前置条件失败（文件缺失、日志目录无法创建、进程启动失败、启动后立即退出）
都不会上报 `SERVICE_RUNNING`。

### 停止 / 关机

```text
SERVICE_CONTROL_STOP / SHUTDOWN --> SERVICE_STOP_PENDING（CheckPoint/WaitHint）
    --> 向 webdav.exe 进程组发送 CTRL_BREAK_EVENT --> 等待退出（默认 12s）
    --> 超时 TerminateProcess --> SERVICE_STOPPED
```

### 异常退出与 SCM Recovery

`webdav.exe` 异常退出时，Shell 直接以非零码终止，不向 SCM 上报
`SERVICE_STOPPED`，从而触发 Recovery（60 秒后自动重启）。

## 日志

服务日志写入 `logs\webdav.log`：Wrapper 自身的消息以 `[wrapper]` 前缀输出，
webdav 的输出由 hacdias/webdav 的 zap 日志写入同一个文件。文件内容是 **UTF-8**
（不存在 GBK 转换），但 hacdias/webdav 默认 `log.colors: true`，会在文件里留下
ANSI 颜色码（形如 `ESC[34mINFO ESC[0m`，粘贴显示为 `[34mINFO[0m`）。要关掉
颜色，在 `config.yaml` 里设置：

```yaml
log:
  format: console
  colors: false
  outputs:
    - stdout
    - stderr
```

或直接用 `format: json` 输出结构化 JSON 日志。若日志里的中文在 Windows
PowerShell 5.1 / 老版记事本中显示为乱码，是查看工具按 GBK 解码 UTF-8 所致：
新版 Shell 会在新建日志文件时写入 UTF-8 BOM 帮助识别，或改用 PowerShell 7 /
VS Code / Notepad（新版）查看。

## 调试 Shell（前台模式）

```powershell
# 前台运行，Ctrl+C 触发优雅停止
.\WebDAV-Service-Shell.exe --foreground

# 5 秒后自动触发优雅停止（无人值守验证）
.\WebDAV-Service-Shell.exe --foreground --stop-after=5s

# 查看版本
.\WebDAV-Service-Shell.exe --version
```

## 测试

```powershell
go test ./...
go vet ./...
```

测试覆盖：版本解析/比较、GitHub 代理候选 URL 与资产选择、Manager 配置合并、
versions 侧车文件、更新全链路（本地 HTTP 模拟 GitHub Release：下载 -> 校验 ->
解压 -> 替换 -> 服务重启）。

## 从旧版（tiny_webdav_service）迁移

旧版服务名 `tiny_webdav_server` 与旧二进制 `tiny_webdav_service.exe` 不再使用。
新 Manager 的 `install` 会先清理旧服务再创建 `webdav_service_shell`；
`uninstall` 也会同时清理旧服务。部署目录里的旧 exe 可手动删除。
