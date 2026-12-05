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

### 1. Windows 安装包、独立设置界面与极简托盘
- **推荐下载安装包**：`ClipDav-Setup-windows-amd64.exe`（支持一键安装、自动注册开机后台服务、开始菜单/桌面快捷方式）。也可直接下载绿色单文件 `clipdav-windows-amd64.exe`。
- **左键打开 GUI、关闭即释放内存**：左键点击右下角托盘图标（或点击桌面快捷方式）以**独立进程**打开中文设置窗口；点击「关闭窗口」后 GUI 进程彻底退出、100% 释放界面内存，后台仅保留极低内存托盘服务常驻。
- **极简右键托盘菜单**：右键托盘只保留 **「开启同步」**、**「开机启动」**、**「退出」** 三项。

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
2. **后台全自动模式（二选一）**：
   - **免第三方全自动（推荐：无障碍 + 悬浮窗）**：无需安装 Shizuku、重启不失效。点击 **开启悬浮窗权限** 与 **开启无障碍服务** 授予系统权限后，复制内容或切换应用时会自动通过 1px 透明悬浮窗读取并上传。
   - **Shizuku 全自动（高阶）**：安装并启动 **Shizuku**（无线调试或 Root），回到 ClipDav 点击 **授权 Shizuku**，零抢焦点实时同步。
3. **启动常驻**：点击 **启动状态栏常驻同步**，并建议将 ClipDav 加入系统「电池优化白名单」。
4. **无权限兜底模式**：即使不开无障碍和 Shizuku，电脑 → 手机依然全自动写入；手机 → 电脑可下拉状态栏点常驻通知上的 **「发送剪贴板」** 按钮（或快捷磁贴）一键上传。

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
