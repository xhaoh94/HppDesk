# HppDesk

EasyTier 组网客户端，使用 Go + [mygo](https://github.com/egoist/mygo) 编写，支持 Windows、Linux 与 Android。

仓库：https://github.com/xhaoh94/HppDesk

下载：[GitHub Releases](https://github.com/xhaoh94/HppDesk/releases)

## 界面预览

| 组网概览 | 配置管理 |
| :---: | :---: |
| ![组网概览](docs/screenshots/overview.png) | ![配置管理](docs/screenshots/profiles.png) |
| **远程桌面** | **本机远程设置** |
| ![远程桌面](docs/screenshots/remote.png) | ![本机远程设置](docs/screenshots/remote-settings.png) |
| **画质设置** | **文件传输** |
| ![画质设置](docs/screenshots/remote-quality.png) | ![文件传输](docs/screenshots/remote-files.png) |
| **深色主题** | **Android 远程控制** |
| ![深色主题](docs/screenshots/settings-dark.png) | ![Android 远程控制](docs/screenshots/remote-phone.png) |

## 功能

- 多套 EasyTier 网络配置，支持导入 / 导出
- 支持 EasyTier 组网和局域网 IPv4 直连，可手动输入地址连接，并按设备保存画质设置
- 远程桌面：Windows x64 / Linux Dev 可共享或控制桌面，Android 可查看和控制 Windows 电脑；支持键鼠控制、同步剪贴板、双向文件传输、传输声音、隐私屏、断开后锁屏与系统密码解锁
- 在「配置 → 节点」弹窗查看社区公共节点状态，复制地址或将节点加入当前配置
- 节点列表支持 NAT 类型中文显示，统一统计已组网节点数
- 节点卡片、配置卡片与配置弹窗内的初始节点支持拖拽调整顺序
- 连接状态、虚拟 IP、节点列表、运行日志；启动自动连接后会立即刷新一次状态
- 开机自启、静默启动（Windows / Linux）；自动连接（Windows / Linux 启动后自动连接，Android 打开应用后自动连接上次配置）
- Android 8.0+（API 26），VpnService 组网，主包内置 fork 版 EasyTier 内核；自动把网络中其它节点广播的子网代理网段加入 VpnService 路由
- Android 启动时最多等待 30 秒获取 DHCP 地址，使用固定地址时跳过等待。支持事件的内核会在运行期间更新代理网段和虚拟 IP，地址冲突恢复后重新绑定 TUN。旧内核只应用启动时的路由快照。
- 客户端按事件刷新节点，并在运行期间每 15 秒核对一次中转路由。安卓应用进入后台时暂停定时核对。
- 深色 / 浅色 / 跟随系统主题

## 远程桌面（Windows x64、Android 和 Linux Dev）

[Linux x64 Dev](remote/linux/README.md) 和 Windows 均可控制其他设备，也可接受连接。Linux 控制端需要 FFmpeg，被控端需要支持 wlr-screencopy 的 Wayland 桌面。Linux 发布包已内置该组件。

两端都需安装含远程组件的 HppDesk。在被控电脑打开「远程 → 本机」，点击「访问密码」，输入一次后保存。密码至少 6 个字符，可使用字母、数字或符号。保存密码不会自动开放访问。按需启用「键鼠控制」等权限，再打开「远程访问」开关。

| 连接方式 | 被控端 | 查看端 |
| --- | --- | --- |
| EasyTier 组网 | 连接已启用加密和虚拟网卡的网络，打开「远程访问」开关 | 在「远程 → 组网」中点击「连接」，也可从组网页的节点卡片打开 |
| 局域网直连 | 打开「远程访问」开关，在「本机地址」卡片选择并复制局域网 IPv4 地址 | 在「远程 → IP 直连」输入被控端显示的 IPv4，点击「连接」。两端须在同一私有子网，无需加入组网 |

远程页的「IP 直连」可手动输入组网内设备或同一局域网设备的 IPv4 地址。若地址同时匹配两种网络，手动输入优先选择组网。打开远程页时，有访问记录就先显示「最近」；没有记录时，组网已连接则显示「组网」，组网未开启则显示「本机」。在「最近」中点击「连接」会使用上次的访问方式。组网记录只在原配置中匹配设备名和地址。

查看端输入被控端设置的密码，验证成功后自动连接，无需被控端现场确认。关闭「键鼠控制」后仅能观看。远程访问密码需在重连时重新输入。请使用专用的高强度密码，仅交给可信人员。

无人值守默认关闭。开启后在 HppDesk 运行期间生效，再次启动 HppDesk 时会在原组网配置或原局域网网卡及地址可用后恢复监听。每次只允许一场会话，主动连接其他设备会暂停本机监听。共享时点击「正在共享屏幕」悬浮按钮可返回远程页，点击右侧红色方块可立即断开。在「远程 → 本机」可查看和复制访问地址，并调整权限。要停用自动恢复或修改密码，请先在「远程 → 本机」关闭「远程访问」开关。

若组网时已连通 TCP 17444 但安全握手失败，请检查双方的设备列表和内核代理设置。QUIC 或 KCP 代理可能将来源地址改成本机地址。此时可在被控端编辑当前配置，在「连接代理」中勾选「禁用 QUIC 输入」或「禁用 KCP 输入」，重新组网后刷新设备。

「最近」和「组网」中每台设备占一行，卡片上直接显示地址、系统、连接状态、访问时间和画质。点击卡片主体或连接按钮即可连接，右侧菜单可复制 IP、传输文件或管理已保存的系统密码。进入远程页、点击「刷新设备」或组网成员及地址变化时会检测远程服务。后台同步延迟和流量时，设备位置和已打开的画质面板保持不变。

首次连接使用页面顶部的「默认画质」。连接后，在会话工具栏中调整分辨率上限（720p、1080p（默认）、2K（2560×1440）或 4K（3840×2160））、码率上限（1–50 Mbps）、帧率（24、30、60 或 120 FPS，默认 60）和视频编码（H.264、H.265 或 AV1）。调整会按设备自动保存，编码在下次连接生效，其余三项会在本次会话中生效。画面按被控端屏幕的像素比例缩小到所选上限内，保留原本更低的分辨率，不改变系统显示设置。当前不会根据网速自动切换分辨率。实际帧率还受屏幕刷新率、画面变化、编解码性能和网络状况影响。

控制窗口右上角显示直连或中继、往返延迟、实际帧率、码率、丢包、分辨率和编解码信息。点击连接类型可收起或展开统计。

在被控端的「远程 → 本机」按需开启以下选项。除特别说明外默认关闭。

- **文件传输** 默认开启，可单独关闭，不依赖「同步剪贴板」或键鼠控制权限。桌面端可在设备卡片右侧菜单点击「传输文件」，打开独立双栏窗口：左侧勾选本机文件或文件夹、右侧打开远程目标目录后，点击「传输到右侧目录」上传；右侧勾选远程文件或文件夹、左侧打开本机目标目录后，点击「下载到左侧目录」下载。上传和下载均支持文件与文件夹混合多选、文件夹递归传输及空目录创建；隐藏文件会包含，符号链接、junction 和特殊文件会跳过。同名文件可选择覆盖、跳过或自动重命名，同名文件夹可选择合并、重命名或跳过，并可将其余文件的处理方式统一应用；单个文件失败后继续处理其余文件并汇总结果。文件通过现有访问密码和 17444 端口建立独立连接，可与屏幕控制会话同时运行；上传和下载都会先写入临时文件，校验大小和 SHA-256 通过后再原子替换到目标位置。下载按 1 MiB 分块拉取并显示进度、速度，可随时取消单个任务并继续使用当前连接。暂不支持断点续传及远程删除、重命名或移动。
- **同步剪贴板** 需要键鼠控制权限。Windows 和 Linux 控制端在画面内使用 Ctrl+C 从远端复制，Ctrl+V 把本机剪贴板传到远端并粘贴。也可通过顶部「剪贴板」手动发送或获取。每次最多 128 KiB 文字或 32 个普通文件，文件合计不超过 256 MiB。目录、符号链接和网络路径不支持。接收文件临时保存在用户缓存目录，超过一天后在下次收件时清理。
- **传输声音** 被控端开启后，远程会话会把系统播放的声音传给控制端。Windows 使用 WASAPI 回环采集；Linux 需要系统提供 PulseAudio 或 PipeWire-pulse 的 `parec`、`pactl` 和 `paplay`（或 `pw-play`/`ffplay`）。控制端 Windows/Linux 使用系统音频输出播放，Android 使用 AudioTrack 播放。声音使用独立的数据通道传输，不占用视频码率，但会增加约 0.4 Mbps 的流量。
- **被控时静音** 默认开启，仅在传输声音期间生效，连接结束后自动恢复。Windows 会静音默认播放设备；Linux 会把系统声音路由到临时虚拟输出并静音原输出，已有播放流也会迁入虚拟输出，断开后恢复默认设备和原静音状态。
- **开启隐私屏** 适用于 Windows 10 2004 及更高版本。共享时本机显示黑色遮罩，断开后自动移除，按 Ctrl+Alt+Shift+F11 可在本机紧急断开。遮罩不会禁用本地输入。
- **断开后锁屏** 在画面共享结束时请求系统锁屏。Linux 需要支持 logind 的锁屏程序。
- **允许解锁设备** 适用于支持远程 PAM 验证和 logind 解锁的 Linux 被控端，以及已安装 Credential Provider 的 Windows 被控端（安装版会自动注册）。Windows、Linux 和安卓控制端先验证远程访问密码，再验证对方当前桌面的系统密码。安卓控制端在登录页直接输入系统密码，可选择在手机上记住并一键解锁。首次解锁可选择在控制端保存，之后可点击「一键解锁系统」；也可随时在设备菜单的「修改锁屏密码」中修改或预先填写。系统密码与远程访问密码分开，请为两者设置不同的密码。Windows 启用高权限远程服务后会直接共享和操作锁屏界面，此选项主要作为未启用高权限服务时的解锁回退。
- **保持唤醒** 开启后，本机开放远程访问期间阻止进入睡眠（Windows 使用 `SetThreadExecutionState`，Linux 使用 `systemd-inhibit`），关闭开关或退出后自动恢复。

### 远程开机（WOL）

> 远程开机配置入口当前暂时隐藏，待联调验证通过后开放；底层协议与被控端代发能力已实现。

在设备卡片菜单中选择「远程开机」，填写被控电脑网卡的 MAC 地址和局域网 IPv4 地址，然后选择发送方式：

- **本机发送** 仅在控制端与目标处于同一局域网时可用（安卓使用当前 Wi-Fi 或以太网地址，排除组网 VPN），向同网段定向广播魔术包到 UDP 9 端口。
- **组网节点中继** 由组网内一台在线设备代为发送。中继节点使用已保存的访问密码登录后，只会在它自己与目标同网段时发包，随后关闭连接。只有在控制端保存过该组网节点访问密码且节点桌面未锁定时才会出现在中继列表中。

首次连接成功后会记录被控端上报的网卡信息并自动填入空白字段，发送后稍等片刻再连接即可。目标电脑需在 BIOS 和网卡驱动中启用 Wake on Magic Packet，并关闭 Windows 快速启动。

默认使用 H.264。选择 H.265 或 AV1 时，电脑需能从 `PATH` 启动 FFmpeg。被控端分别需要 `libx265` 或 `libaom-av1`，桌面查看端分别需要 `hevc` 或 `libdav1d`。这些编解码器使用 CPU，帧率偏低时可调低分辨率或改用 H.264。安卓使用系统解码器，支持的编码取决于设备；连接时若本机不支持所选编码或电脑缺少对应编码器，会自动改用可用的编码并按设备保存结果。

仅共享主显示器的 SDR 画面。Windows 上首次开启「远程访问」或高权限远程服务未运行时，会请求管理员权限（UAC）并自动安装、更新和启动高权限远程服务（系统服务 `HppDeskRemote`）；之后关闭再开启远程访问不再重复弹出 UAC：由受保护的 SYSTEM 服务为当前活动会话启动交互式 SYSTEM worker，可跟随并操作管理员窗口、UAC 提权提示和锁屏界面，会话工具栏同时提供「Ctrl+Alt+Del」按钮。服务与远程组件位于 `%ProgramData%\hppdesk`，普通用户只有读取和执行权限；未安装或未启用服务时会回退到普通用户权限 worker，无法操作管理员窗口、UAC 和锁屏界面，但仍可使用已保存的系统密码解锁。便携或开发版同样在首次开启「远程访问」时弹出 UAC，也可手动执行 `hppdesk.exe --install-remote-service`；卸载执行 `--remove-remote-service`。连接失败时请检查对方是否已开启「远程访问」，以及防火墙是否允许受信网络中的 `hppet-remote.exe` 使用 TCP 17444 和动态 UDP 端口。无需公网端口映射。

### 用安卓手机测试

1. 电脑保持登录、解锁并开启远程访问。安卓 8.0 及以上的 ARM64 手机安装 arm64 版，x86_64 模拟器安装 x86_64 版。
2. **局域网直连**可以跳过 VPN 组件。手机和电脑在同一私有子网，打开手机「远程」，输入电脑「本机地址」卡片显示的 IP，点「连接」并输入访问密码。
3. **EasyTier 组网**需要手机「设置」中的 VPN 服务组件 0.1.14 或更高版本。升级旧组件后重新连接，再到「远程 → 组网」点选电脑。旧组件会让主应用的流量绕过组网。
4. 电脑允许控制时，在「鼠标」设置中可选择两种操作方式：「鼠标指针」模式下在画面上滑动会按相对位移移动鼠标指针（含上下黑边，不移动远端指针到手指位置），点击或虚拟左右键在当前指针位置点击；「屏幕触摸」模式下点击会直接在触摸位置触发左键，长按右击，单指拖动为按住左键拖动。双指滚动。「键盘」可发送文字和常用按键。被控端允许剪贴板时可在键盘栏双向复制文字。点「操作 → 显示」可独立调整分辨率、码率和帧率，也可选择下次连接的视频编码，点右上角连接类型切换统计显示。全屏后点「菜单」恢复工具栏。离开应用将结束会话。

本项目使用 GNU AGPL-3.0 许可证，远程桌面组件基于 TailRemote（AGPL-3.0）修改。详见 [许可证](#许可证) 与 [安卓构建和许可说明](remote/android/README.md)。

## 与代理软件共用组网（Android）

同一用户只能有一个系统 VPN。其他应用已在使用 VPN 时，HppDesk 会拦截手动连接和启动自动连接，不会主动接管。要在代理运行期间访问组网设备，代理软件需支持 `main(config)` 形式的 JavaScript 扩展脚本和兼容 Mihomo 的 `type: easytier` 出站。

1. 打开 HppDesk「配置」中的已有配置，选择「导出脚本」。检查虚拟网段；DHCP 配置可以在组网运行时读取实际地址，也可以手动填写。远端子网按需填写，不要把本机发布的局域网或默认路由填进去。
2. 在代理软件中导入或粘贴脚本，关联当前配置或订阅并应用，使用规则模式。已有其他脚本时需自行合并。**脚本包含网络密钥，请勿上传或公开分享。**
3. 若目标位于 `10.0.0.0/8`、`172.16.0.0/12` 或 `192.168.0.0/16`，请检查 VPN 的私有地址绕过和排除路由。优先为目标网段添加例外；不支持例外时，关闭「绕过私有路由地址」并按提示重启 VPN。关闭后其他局域网流量也会由代理规则处理，请检查相应的直连规则。
4. 手机首次发起匹配的访问时，Mihomo 才会按需启动 EasyTier 出站。请访问另一节点虚拟 IP 上已开启的 TCP 服务（如网页或远程桌面），不要只测 Ping。此时不是 HppDesk 内核在后台组网，不能保证反向访问等功能与完整 VPN 等价。

**VPN 释放后自动恢复组网**：新版服务组件对每次已连接的会话自动启用，无需设置。旧版用户更新主包后，请在「设置 → VPN 服务组件」点击「更新服务组件」。只有其他 VPN 接管并释放后，HppDesk 才会尝试恢复原会话。主动断开或在首页、通知中取消恢复后，不会自动重连。等待状态只保留在服务进程内，遵循「服务随应用退出」设置。若系统要求重新授权，请手动连接。

## 公共节点监控数据来源

「配置 → 节点」弹窗展示的社区公共节点信息来自社区 Uptime Kuma 监控站
[info.qtet.cn/uptime](https://info.qtet.cn/uptime) 的 status-page API，相关实现在
[`go/internal/core/monitor.go`](go/internal/core/monitor.go)：

| 用途 | 接口 |
| --- | --- |
| 节点分组与监控项列表 | `GET https://info.qtet.cn/uptime/api/status-page/easytier` |
| 在线心跳、延迟与 24h 可用率 | `GET https://info.qtet.cn/uptime/api/status-page/heartbeat/easytier` |

界面通过 `go/internal/core` 的 `monitor` 模块获取加工后的数据；会过滤官网 / 文档 / web 控制台分组、`[web]` 前缀项以及地址被打码的节点，
只保留带 `tcp://` / `udp://` 地址的可连接节点。接口可用性由该监控站决定，站点不可用时节点列表会为空。

## 项目结构

```text
go/                 Go 版主程序（当前实现）
  internal/app/     界面：页面、组件、主题与拖拽交互
  cmd/hppet-remote/ Windows 查看和被控进程
  internal/remote/  进程通信、信令协议与网络范围
  internal/core/    业务逻辑：配置、内核、监控、更新、组网
  build/windows/    Windows 安装升级扩展与隔离回归测试
  modules/          mygo 原生模块（androidbridge 等）
  resources/        打包资源
  dist/             构建产物
remote/             TailRTC、Windows 采集解码、Android 接收组件及构建脚本
android/
  vpn-service/      服务包 com.hplusplus.hppdesk.vpn（VpnService、内核、TUN）
  shared/           服务包共用的 AIDL / 工具代码
ci/                 NSIS 安装包脚本等构建辅助
updates/            桌面更新清单（备用端点）
assets/             应用图标
docs/screenshots/   README 界面截图
```

## 开发

### 桌面

Windows x64 完整包需先在仓库根目录运行 `pwsh -File remote/build.ps1`，再执行下方 MyGO 构建命令。更改远程组件后请重新运行脚本。所需工具、测试和许可证见 [远程组件说明](remote/README.md)。

```bash
cd go
go tool mygo build                 # 构建当前平台，产物在 dist/<os>-<arch>/
go tool mygo build -skip-installer # 跳过 NSIS 安装包
```

界面测试会把截图写入 `go/.ui-shots/`；README 展示的截图位于 `docs/screenshots/`。

Windows 界面默认以普通用户权限运行；创建虚拟网卡时由独立提权助手（计划任务 `hppdesk-core-helper`，未注册时首次连接弹出 UAC 授权）启动内嵌 EasyTier 内核。助手与受保护内核文件位于 `%ProgramData%\hppdesk`，普通用户只有读取/执行权限。安装或更新新版时会注册 `HppDeskRemote` 高权限远程服务、受保护的提权助手，修复已启用的旧自启任务，并保持未开启或手动禁用的任务原样。首次开启「远程访问」或高权限远程服务未运行时会弹出 UAC 完成安装或启动，之后重复开关远程访问无需再次授权，也无需单独设置开关。开机自启通过计划任务 `hppet-autostart` 以普通权限在当前用户登录时启动，允许使用电池供电，运行时间不限。

Linux 桌面端支持 X11 和 Wayland。开机自启使用 `~/.config/autostart/hppet.desktop`。

「静默启动」只在登录自启（`--autostart`）时把窗口隐藏到托盘。手动启动仍显示主窗口。「启动后自动连接」独立生效，在内核和权限就绪时连接上次使用的配置。

### Android

前置要求：

- JDK 17（Android Studio 自带 JBR 即可）
- Android SDK 36 和 NDK 27.2.12479018
- Go 1.27+、Python 3.9+、CMake 3.22+、Ninja、tar 和 curl

构建 APK：

```bash
python3 remote/android/build.py             # 仓库根目录，Windows 可用 python
cd go
go tool mygo build -platform android/amd64   # 模拟器（x86_64）
go tool mygo build -platform android/arm64   # 真机
```

两个架构会输出同名 APK，请在构建第二个架构前另存第一个。修改原生接收组件后重新运行构建脚本。签名由 `mygo.json` 的 `android.keystore` 配置，未配置时使用 debug 签名。主包和 VPN 服务包需要相同签名。更新 VPN 源码或更换签名时，在 android 目录执行 `./gradlew :vpn-service:assembleRelease`，将生成的 vpn-service-release.apk 复制到下述 assets 目录并命名为 vpn-service.apk，再构建主包。

Android 使用双包架构：

- 主包 `com.hplusplus.hppdesk`：负责 UI、配置、节点展示和安装引导；
- 服务包 `com.hplusplus.hppdesk.vpn`：持有 `VpnService`、EasyTier 内核、TUN、通知和路由监测，**没有桌面图标**；
- 服务包源码在 `android/vpn-service`，构建产物 `vpn-service.apk` 内置在
  `go/modules/androidbridge/kotlin/src/main/assets/`，但**不会在应用启动时自动安装**；
  用户需要在「设置 → VPN 服务组件」里手动点安装；
- 主包被划掉或被 Flyme 强杀时，服务包仍可继续组网；点主包「断开连接」会停止服务包；勾选「服务随应用退出」后，主包退出会通知服务包停止；
- 卸载主包会停止 VPN，并弹出通知引导用户卸载服务包（Android 不允许一个应用静默卸载另一个应用）。

主包内置 fork 的 EasyTier 内核，不需要在应用内下载或切换内核。开始新连接时，如果内核摘要变化，主包会先重启仍持有旧库的空闲服务进程。接管已有会话时不会为更新内核强制重启服务。


## 编译内核（独立仓库）

0.3 使用由 EasyTier v2.7.2 分叉的 [EasyTier-fastp2p](https://github.com/xhaoh94/EasyTier-fastp2p) fork。修改 fork 后需要重新编译、同步以下文件，再构建 Go 客户端；单独更新 FastP2P 参考仓库或只打包客户端不会更新内核。

| 目标 | fork 的 `target/<目标>/release/` 产物 | 主仓库目标目录 |
| --- | --- | --- |
| `aarch64-linux-android` | `libeasytier_android_jni.so` | `go/internal/core/embedded/arm64-v8a/` |
| `x86_64-linux-android` | `libeasytier_android_jni.so` | `go/internal/core/embedded/x86_64/` |
| `x86_64-pc-windows-msvc` | `easytier-core.exe`、`easytier-cli.exe`、`Packet.dll`、`wintun.dll`、`WinDivert64.sys` | `go/internal/core/embedded/windows_amd64/` |
| `x86_64-unknown-linux-gnu` | `easytier-core`、`easytier-cli` | `go/internal/core/embedded/linux-amd64/` |

在 fork 根目录执行（Android 需要配置 NDK、`LIBCLANG_PATH` 和对应架构的 bindgen 头文件路径）：

```bash
cargo test --locked -p easytier-core --lib
cargo ndk -t x86_64 -P 24 build --locked --release -p easytier-android-jni
cargo ndk -t arm64-v8a -P 24 build --locked --release -p easytier-android-jni
cargo build --locked --release --target x86_64-pc-windows-msvc -p easytier --bin easytier-core --bin easytier-cli
cargo build --locked --release --target x86_64-unknown-linux-gnu -p easytier --bin easytier-core --bin easytier-cli
```

### 独立的上游版本构建

[xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 还提供上游 tag 的独立构建，不会自动包含本地 fork 修改：

- **Build EasyTier FFI**：编译 `libeasytier_ffi.so`，发布 `ffi-<tag>` Release
- **Build EasyTier JNI**：编译 `libeasytier_android_jni.so`，发布 `kernel-<tag>` Release

JNI 对 EasyTier v2.6.x 会在构建时把 `easytier-ffi` 静态合并进 JNI，因此运行时不需要额外的 FFI sidecar。

手动触发方式：

1. 打开 `xhaoh94/hppet_kernel` 的 **Actions → Build EasyTier JNI → Run workflow**
2. 填入 EasyTier tag，例如 `v2.7.1`
3. 构建完成后自动创建 `kernel-v2.7.1` Release，包含三个 ABI 的 JNI、`manifest.json` 和 `SHA256SUMS.txt`

## 应用发布

通过 GitHub Actions 的 `Build All Platforms` workflow（`.github/workflows/build-all.yml`）手动触发，本地不需要构建或上传：

```bash
gh workflow run build-all.yml --ref main \
  -f signed=true -f release=true -f draft=false -f version=0.3.0
```

- 版本号读取自 `go/mygo.json`，输入的 `version` 用于校验一致
- Windows：`HppDesk-setup-<版本>-amd64.exe` 及其 `.sig`
- Linux：完整版 `HppDesk-linux-x86_64.AppImage`、系统依赖版 `HppDesk-linux-x86_64-lite.AppImage` 与 `HppDesk-<版本>-linux-amd64.tar.gz`（均含 `.sig`），另附 `install.sh`、`PKGBUILD` 与图标。Linux 包同时包含 `hppet-remote` 远程组件；完整版 AppImage 内置 `libx264.so` 与独立目录的最小 `ffmpeg`，lite 版与 tar.gz 不内置编解码依赖，使用系统的 `x264` 和 `ffmpeg`
- Android：`HppDesk-android-arm64-release.apk`、`HppDesk-android-x86_64-release.apk`
- 各平台 job 先创建草稿 Release；`summary` job 生成 `latest.json`（含 `windows-x86_64`、`linux-x86_64`、`linux-x86_64-lite` 与 `linux-x86_64-tar`）与 `SHA256SUMS.txt`，在 `draft=false` 时正式发布并同步 `updates/latest.json`

需要在 GitHub Secrets 中配置 `ANDROID_KEYSTORE_BASE64`、`ANDROID_STORE_PASSWORD`、`ANDROID_KEY_ALIAS`、`ANDROID_KEY_PASSWORD`、`TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD`。`draft=true` 时只创建草稿，确认后手动 `gh release edit app-v<版本> --draft=false --latest` 并同步 `updates/latest.json`。

Windows 安装包由 MyGo 调用 NSIS 生成，输出在 `go/dist/windows-amd64/`。`go/mygo.json` 的 `windows.installerInclude` 引入 [installer.nsh](go/build/windows/installer.nsh)。`ci/installer.nsi` 仅用于旧客户端。

发布前可在 Windows、PowerShell 7 和 NSIS 3.13 环境下，从仓库根目录运行 `pwsh -File go/build/windows/test-installer.ps1`。脚本从项目锁定的 MyGo 版本生成安装模板，用临时程序、目录和独立的 HKCU 测试项验证升级与卸载，无需修改已安装的 HppDesk 或系统自启任务。

Linux AppImage 被控端需要 Wayland 合成器支持 `zwlr_screencopy_manager_v1`、`zwlr_virtual_pointer_manager_v1` 与 `zwp_virtual_keyboard_manager_v1`（不支持 X11 和仅提供桌面门户的环境），并依赖系统的 `libwayland-client`。完整版 AppImage 已内置 `libx264.so` 和私有目录的 `ffmpeg`，默认 H.264、可选 H.265 / AV1 编码以及 Linux 控制端解码均无需另装编码工具；lite 版 AppImage、tar.gz 或 PKGBUILD 安装时需要系统安装 `x264`（或 `openh264`）及 `ffmpeg`。普通物理机可直接使用已有物理屏幕，新增虚拟屏幕仍仅支持 VMware vmwgfx 环境。


## 应用更新

应用启动时会静默检查一次更新，也可以在「设置 → 应用版本」手动检查。

### 桌面

桌面更新清单按顺序尝试：

1. `https://github.com/xhaoh94/HppDesk/releases/latest/download/latest.json`
2. `https://raw.githubusercontent.com/xhaoh94/HppDesk/main/updates/latest.json`
3. `https://cdn.jsdelivr.net/gh/xhaoh94/HppDesk@main/updates/latest.json`

清单包含当前平台的下载地址与 minisign 签名，下载后先校验签名再安装：
Windows 运行安装包（`/P /UPDATE /R`，安装完成后自动重启）；Linux 替换当前 AppImage，或替换 `install.sh` 安装的 `~/.local/hppet.app` 目录。

Linux 的三种安装包各自使用独立更新通道，避免互相覆盖：

- 完整版 `HppDesk-linux-x86_64.AppImage`：读取 `platforms.linux-x86_64`，更新后仍为内置 `libx264`/最小 `ffmpeg` 的完整版
- 系统依赖版 `HppDesk-linux-x86_64-lite.AppImage`：AppRun 注入 `HPPET_APPIMAGE_FLAVOR=lite`，读取 `platforms.linux-x86_64-lite`，更新时下载 `HppDesk-linux-x86_64-lite.AppImage`，仍使用系统 `x264`/`ffmpeg`；应用内更新会直接替换当前 lite AppImage
- `install.sh` 安装的 tar.gz：通过主程序位于 `~/.local/hppet.app/hppet` 识别（不需要环境变量），读取 `platforms.linux-x86_64-tar`，下载 `HppDesk-<版本>-linux-amd64.tar.gz`，校验 minisign 签名后在 `~/.local` 内安全解压并整体替换 `~/.local/hppet.app`，旧版本保留为 `hppet.app.bak`；命令软链接和桌面入口路径不变

通过 PKGBUILD 或其他系统包管理器安装的程序（例如 `/usr/bin/hppet`）不属于用户目录布局，不能也不应该自更新，请继续用包管理器升级。旧版 tar.gz（例如 0.3.0）还没有 tar.gz 更新逻辑，需要先手动安装一次包含该逻辑的新版 tar.gz，之后才能使用应用内更新。

发布 0.3 时，`latest.json` 中的 `platforms.windows-x86_64` 指向该次构建的 **NSIS 安装包**（例如 `HppDesk-setup-0.3.0-amd64.exe`），`platforms.linux-x86_64` 指向 **完整版 AppImage**（`HppDesk-linux-x86_64.AppImage`），`platforms.linux-x86_64-lite` 指向 **系统依赖版 AppImage**（`HppDesk-linux-x86_64-lite.AppImage`），`platforms.linux-x86_64-tar` 指向 **tar.gz**（`HppDesk-<版本>-linux-amd64.tar.gz`），并分别填写对应安装包的 minisign 签名。0.2 的更新器可以直接调用 Windows 安装包。

- 安装器优先沿用 0.2 卸载项 `hppet` 记录的原目录，包括自定义路径。升级后仅保留 `com.hplusplus.hppdesk` 卸载项，后续更新继续使用该目录。
- 兼容旧 0.3.2 安装标识 `com.ylk.hppet`：新版安装程序会原地替换其程序与卸载器并清理旧卸载项；卸载维护入口同时兼容 `hppdesk.exe` / `hppet.exe` / `hppet-desktop.exe` 历史入口名。
- 两个版本已分别登记时，合并到 0.2 目录并清理另一目录的程序文件。保留用户其他文件和 `%APPDATA%\com.hplusplus.hppdesk` 下的配置。
- 无法确认原目录时会停止自动升级。可从托盘退出 HppDesk，手动运行安装包并选中已有主程序的目录。文件仍被占用时也会停止安装。

### Android

- 更新包来自 GitHub Release 中最新的 `app-v*` 正式版本
- 优先使用与设备 ABI 匹配的 `HppDesk-android-<abi>-release.apk`（如 `HppDesk-android-arm64-release.apk`、`HppDesk-android-x86_64-release.apk`）；没有时依次回退到 `HppDesk-android-universal-release.apk`、`HppDesk-android-universal.apk`、`HppDesk-Android.apk`、`HppDesk-android-release.apk`，并继续兼容旧版 `hppet-android-*` 命名
- 下载交给系统下载管理器在后台完成，应用内同步显示下载进度；完成后校验 Release 资产公布的 SHA-256，并复制到应用私有目录 `files/updates`
- 点击「安装更新」打开系统安装器，首次需要允许 HppDesk 安装未知应用；安装包保留在私有目录，不会被系统下载器或外部存储清理删掉
- 发布新版本时必须同步更新 `go/mygo.json` 的 `version` 与 `android.versionCode`；为兼容 0.2.x 的旧 `versionCode`，使用 `major×1000000 + minor×10000 + patch×100`（例如 0.3.0 为 `30000`），否则 Android 会按降级拒绝覆盖安装
- `go/mygo.json` 的 `android.launcherAlias` 固定为旧版启动入口 `dev.cpui.CpuiActivity`，用于保留并刷新 0.2.x 桌面快捷方式的名称和图标，避免升级后仍显示旧名称或出现重复图标

## 安卓端已知限制

- 暂不支持「无 TUN 模式」；该选项在安卓配置页已隐藏
- 暂未实现系统开机自启；目前是「打开应用后自动连接上次配置」
- 目前以单实例方式运行，多配置同时组网尚未开放
- 安卓端运行日志面板暂只显示 HppDesk 事件；EasyTier 详细日志可用 `adb logcat -s EasyTier-JNI` 查看
- Linux 首次连接需要一次 pkexec 授权以给内核设置 `CAP_NET_ADMIN`，之后免密

## 许可证

本项目使用 [GNU Affero General Public License v3.0](LICENSE)（AGPL-3.0-only）许可证。

远程桌面组件部分基于 [TailRemote](https://github.com/LewisOrton/tailremote)（AGPL-3.0）修改，EasyTier 使用 LGPL-3.0 许可证，其他第三方组件保留各自许可，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 相关项目与第三方组件

- [EasyTier](https://github.com/EasyTier/EasyTier)：组网内核，LGPL-3.0。
- [hppet_kernel](https://github.com/xhaoh94/hppet_kernel)：EasyTier FFI 与 Android JNI 的独立构建仓库。
- [mygo](https://github.com/egoist/mygo)：桌面与 Android 应用框架。
- [TailRemote](https://github.com/LewisOrton/tailremote)：远程桌面使用的 TailRTC 及 Windows 采集、输入组件来源，AGPL-3.0。
- [Mbed TLS](https://github.com/Mbed-TLS/mbedtls)：远程组件 DTLS 使用的加密库，Apache-2.0。
- [FFmpeg](https://ffmpeg.org/)：H.265 / AV1 软件编解码依赖。
- [Uptime Kuma](https://github.com/louislam/uptime-kuma)：社区公共节点监控页 `info.qtet.cn/uptime` 使用的监控系统。
- [Mihomo](https://github.com/MetaCubeX/mihomo)：`type: easytier` 代理出站兼容的参考实现。
- [NSIS](https://nsis.sourceforge.io/)：Windows 安装包制作工具。

完整第三方许可与声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
