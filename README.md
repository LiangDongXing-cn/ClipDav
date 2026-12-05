# ClipDav

极简、超轻量的跨平台剪贴板同步工具，只同步**最新一条纯文本**，基于 **WebDAV** 中转与 **AES-256-GCM** 端到端加密：

- **Windows 端**（Go + 原生 Win32 API，无额外运行时）：系统托盘常驻、事件驱动监听剪贴板（`WM_CLIPBOARDUPDATE`）、注册表开机自启。
- **Linux 端**（Go + D-Bus StatusNotifierItem）：支持 Wayland（`wl-clipboard`）与 X11（`xclip`/`xsel`）、桌面托盘常驻（无托盘时自动降级为后台守护进程）、XDG 开机自启。
- **Android 端**（纯原生 Kotlin + XML + Shizuku）：状态栏常驻前台服务、接入 **Shizuku** 免 Root 后台全自动监听/同步（未启用 Shizuku 时自动保留通知栏「发送剪贴板」与快捷磁贴兜底方案）。

---

## 一、 WebDAV 配置（以坚果云为例）

1. 在坚果云网盘根目录新建文件夹 `ClipDav`。
2. 打开坚果云「账户信息」→「安全选项」→「第三方应用管理」，添加一个应用并生成**应用密码**。
3. 在各端填入：
   - **WebDAV 地址**：`https://dav.jianguoyun.com/dav/ClipDav/`
   - **用户名**：坚果云账号邮箱
   - **密码**：应用密码
   - **加密口令（`secret_key`）**：各端保持一致的任意口令（留空则明文传输）。
   - **轮询间隔**：坚果云免费版建议设为 `5` 秒以上；自建 WebDAV（NAS / VPS）可设为 `1~2` 秒。

---

## 二、 PC / Linux 端使用说明

### 1. Windows 独立设置界面与低内存分离架构
- **图形界面设置**：首次运行未配置、左键点击托盘图标、再次双击 `clipdav-windows-amd64.exe` 或右键托盘选择 **「打开设置界面」**，都会以**独立进程**（`-gui`）打开中文设置窗口（支持填 WebDAV 地址、账号密码、加密口令、轮询间隔、开机自启、测试连接）。
- **关闭即释放内存**：点击「关闭窗口」后 GUI 进程彻底退出，100% 释放界面内存；后台仅保留纯原生 Win32 托盘服务进程极低内存常驻。
- **全中文托盘菜单**：右键托盘支持「打开设置界面 / 立即同步 / 暂停同步 / 开机自启 / 打开配置文件 / 重载配置 / 退出后台服务」。

### 2. 配置文件路径
首次运行会自动生成默认配置文件：
- **Windows**：`%APPDATA%\ClipDav\config.json`
- **Linux**：`$XDG_CONFIG_HOME/clipdav/config.json`（默认 `~/.config/clipdav/config.json`）

也可以手动指定路径：
```bash
./clipdav -config /path/to/config.json
```

配置文件内容示例：
```json
{
  "webdav_url": "https://dav.jianguoyun.com/dav/ClipDav/",
  "username": "you@example.com",
  "password": "your-app-password",
  "secret_key": "shared-e2e-password",
  "device_id": "win-a1b2c3d4",
  "poll_interval_sec": 5,
  "max_bytes": 524288,
  "timeout_sec": 10
}
```
在托盘菜单中点击 **打开配置文件** 修改保存后，点 **重载配置** 即可生效，无需重启。

### 3. Linux 剪贴板依赖
Linux 端需要安装对应桌面环境的剪贴板命令行工具：
- **Wayland**：安装 `wl-clipboard`（提供 `wl-copy` / `wl-paste`）
- **X11**：安装 `xclip` 或 `xsel`

---

## 三、 Android 端使用说明

1. 安装 APK 后打开 ClipDav，填写 WebDAV 地址、账号密码、加密口令，点击 **测试连接** 验证通过。
2. **后台全自动模式（推荐）**：
   - 安装并启动 **Shizuku**（通过无线调试或 Root 激活）。
   - 回到 ClipDav 点击 **授权 Shizuku**。
   - 点击 **启动状态栏常驻同步**，并建议将 ClipDav 加入系统「电池优化白名单」。
3. **无 Shizuku 兜底模式**：
   - 电脑复制 → 手机后台自动写入剪贴板（无需任何额外权限）。
   - 手机复制 → 下拉状态栏点击常驻通知上的 **「发送剪贴板」** 按钮（或下拉快捷磁贴），瞬间拉起透明窗口读取并上传。

---

## 四、 编译构建

### Desktop（Windows & Linux）
在项目根目录执行：
```powershell
.\scripts\build-desktop.ps1
```
产物输出至 `dist/`：
- `dist/clipdav-windows-amd64.exe`
- `dist/clipdav-linux-amd64`
- `dist/clipdav-linux-arm64`

运行 Go 单元测试：
```powershell
cd desktop
go test -v ./...
```

### Android APK
- 使用 **Android Studio** 打开 `android/` 目录直接 Run / Build APK；
- 或在配置了 Android SDK（`ANDROID_HOME`）与 Gradle 8.11+ 的环境中执行：
  ```bash
  cd android
  gradle assembleDebug
  ```
- 仓库同时附带 `.github/workflows/build.yml`：
  - 每次 `push` 到 `main`/`master` 会自动测试并构建 Windows、Linux 与 Android APK 产物（可在 Actions 页面下载）。
  - 推送 `v*` 标签（例如 `git tag v1.0.0 && git push origin v1.0.0`）或在 Actions 页面手动触发时填写 `release_tag`，会自动打包全部三端产物及 `SHA256SUMS.txt` 并发布到 **GitHub Releases**。

---

## 五、 协议文档

跨端同步格式与 AES-256-GCM 加密规范见 [docs/protocol.md](docs/protocol.md)。
