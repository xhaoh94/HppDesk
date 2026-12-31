# hppet Windows x64 远程组件

Linux x64 Dev 控制端和被控端的构建、安装与桌面支持见 [Linux 远程组件](linux/README.md)。

Android 查看端的构建、进程边界与说明见 [安卓接收组件](android/README.md)。

## 构建和测试

使用 Windows x64、PowerShell 7、go/go.mod 指定的 Go、支持 C++20 和 C11 原子的 Visual Studio 2022 17.8+ 或 2026 桌面 C++ 工具和 Windows SDK。将 CMake 3.24+、MinGW-w64 的 x64 gcc 放入 PATH。安装包需要 NSIS 3。Windows N 版需要安装媒体功能包。

在仓库根目录执行以下命令。默认脚本会编译 C 库、DLL 和普通用户进程，运行传输、分片丢失重传与 Go 测试，然后将 3 个文件复制到 go/resources/windows-amd64。主程序仍可在关闭 cgo 时构建。

```powershell
pwsh -NoProfile -File remote/build.ps1 -TestWorker
Set-Location go
go tool mygo build -platform windows/amd64
pwsh -NoProfile -File build/windows/test-installer.ps1
```

- 构建所需的 Mbed TLS 3.6.4 首次运行时从上游下载并校验 SHA-256，可预存到 target/remote/cache/mbedtls-3.6.4.tar.bz2。产物位于 go/dist/windows-amd64。便携使用时须一起复制 hppdesk.exe、hppet-remote.exe、hppet-media.dll 和 hppet-unlock.dll。
- 安装带 libx264 的 FFmpeg 后，脚本还会生成 640×360 测试图，验证视频经过 TailRTC 发送和接收后可以解码，测试硬件可用时的共享纹理及软件回退。无需采集实际桌面或注入键鼠。-TestWorker 额外验证普通用户进程启动、命名管道与退出顺序。
- 安装或更新时，安装器会以管理员权限执行 `--install-windows-unlock`，同时安装 `hppet-unlock.dll`、受保护的内核助手和 `HppDeskRemote` 高权限远程服务；也可单独执行 `hppdesk.exe --install-remote-service` / `--remove-remote-service`。在 Windows 远程设置中首次开启「允许远程访问」（或高权限远程服务未运行时），会弹出 UAC 安装并启动高权限远程服务；之后重复开关远程访问不会再次弹出 UAC。
- 运行脚本前设置 `$env:HPPET_TEST_CODECS = "1"`，可额外测试 4K H.264、H.265 与 AV1 的编码、SDP 协商、SRTP 传输、解码和像素校验。需要下文所列 FFmpeg 编解码器。
- 双机验收时分别测试同一 EasyTier 网络和关闭组网的同一局域网。在两台设备上互换角色，检查密码错误、连续失败限流、仅观看、允许控制、焦点丢失释放按键、切换分辨率和帧率、断网、重连、锁屏、主动断开、重启后恢复以及关闭后保持停用。

### Windows Credential Provider 开发版测试

开发版启动时不会自动提权，也不会自行修改 `System32`。可以在 GitHub Actions 的 Windows job 下载 `HppDesk-windows-dev-package` artifact；其中包含 `hppdesk.exe`、`hppet-unlock.dll` 和 `install-unlock-dev.ps1`。解压后在 PowerShell 7 中执行：

```powershell
pwsh -NoProfile -File .\install-unlock-dev.ps1
```

脚本只在明确执行时弹出一次 UAC，调用与正式版相同的 `--install-windows-unlock` 维护入口，然后核对 `System32` 文件和 64 位 CLSID 注册项。测试结束后执行：

```powershell
pwsh -NoProfile -File .\install-unlock-dev.ps1 -Remove
```

这仍然使用真实的 Credential Provider、LogonUI 和 Winlogon 流程，不使用模拟键盘；它只是把开发版的自动安装改为开发者主动触发。若组件正在被 LogonUI 占用，卸载可能会安排在重启时完成。

## 组件边界

- hppdesk.exe 负责设备列表、网络选择、固定密码注册、共享提示与断开控制。Windows 安装版注册自动启动的 `LocalSystem` 服务 `HppDeskRemote`（`%ProgramData%\hppdesk\hppet-remote.exe --service`）：主进程以普通权限连接用户会话专属的命名管道，服务校验控制端进程位于当前活动会话且属于当前登录用户，再为每次被控连接以 SYSTEM 令牌在活动会话启动交互式 `hppet-remote.exe --worker`，并转发 JSON 行协议。服务停止或控制端退出时会终止对应 worker。服务未运行或不可用时，主进程回退到普通用户权限的本地 worker。高权限服务目录由 SYSTEM/管理员控制写入，普通用户只能读取和执行。
- 仅监听选定 IPv4 的 TCP 17444。组网模式只接收当前节点列表中的地址，局域网模式只接收所选接口同一子网内的私有 IPv4。局域网无需发现服务或扫描。被控端显式开启后保存一个范围和键鼠权限。启动时在同一配置 ID、网络名且启用加密和 TUN 的组网，或相同网卡索引、名称、本机地址和前缀的局域网中恢复。更换 Wi-Fi 后要留意不同网络可能复用相同地址。在不可信网络应关闭访问。
- 协议 hppet-remote/2 使用双向 TLS 1.3 临时证书。密码认证使用 [OPAQUE RFC 9807](https://www.rfc-editor.org/rfc/rfc9807) 默认套件和 Argon2id，将当前 TLS exporter 作为认证上下文。验证通过后才交换 SDP。与旧版临时数字授权协议不互通。查看端不持久化远程访问密码。被控端在本机生成注册记录和服务端密钥，用当前 Windows 用户的 DPAPI 加密后写入 settings.json。复制配置到另一账户后需重新设置密码。启动 SYSTEM worker 时，普通权限主进程先在当前用户下解密注册记录，再通过限制为当前交互用户的命名管道传给高权限服务，不会把明文写入磁盘。
- 本机访问默认关闭，在「远程 → 本机」设置至少 6 个字符的访问密码（可使用字母、数字或符号）后，打开「组网远程」或「局域网访问」。每个来源 IP 每分钟最多 5 次失败或进行中的认证，所有来源合计最多 20 次，成功后清除该来源的计数。启用 `HppDeskRemote` 服务后，Windows 被控端可以共享并操作锁屏、UAC 和管理员窗口，锁屏界面可接收直接输入，工具栏提供 `Ctrl+Alt+Del`；服务通过 `SendSAS` 发送安全注意序列，并在注册表 `SoftwareSASGeneration` 不存在时设为 `1`。未启用服务时只支持已登录且解锁的普通用户桌面。关闭访问会撤销自动恢复，关闭共享提示会结束本次会话。不改变系统登录和 hppet 自启选项。
- TailRTC 使用单一受限地址的 ICE 主机候选、DTLS-SRTP 和 SCTP DataChannel。查看端通过 cgo 调用 hppet-media.dll 的版本化 C 接口。H.264 经 Media Foundation 解码，用 MyGO 原生窗口呈现 D3D11 BGRA 共享纹理或 NV12 位图。工具栏的兼容解码选项可用于显卡不兼容的情况。
- 被控端只在通过授权且媒体通道就绪后启动主屏采集。每个副屏各有一路媒体和按屏幕定位的输入，沿用主连接的认证与权限。仅观看时不注册输入回调，也不能创建虚拟屏幕。SYSTEM worker 会在活动输入桌面（Default 或 Winlogon）之间切换采集和输入线程，并使用当前会话用户的身份与主目录处理文件传输与剪贴板中转文件；普通权限回退 worker 仍受 Windows UIPI 桌面隔离限制。

## 屏幕与窗口

连接后，点主窗口顶部的显示器图标打开「屏幕与窗口」。选「新窗口打开」可单独查看已有副屏，再次选同一屏会切到已打开的窗口。增减实体显示器后可点「刷新」。每台设备最多列出 8 块屏幕，所有窗口共用该设备的画质和剪贴板权限。

「屏幕与虚拟桌面」面板可新增多块虚拟桌面，并可在新增时选择分辨率或对已有虚拟桌面单独调整分辨率。Windows 被控端可同时创建最多 4 块本会话管理的虚拟桌面（受 8 块屏幕上限约束），每块虚拟桌面可在独立窗口中打开；虚拟桌面按创建顺序倒序移除，关闭最后创建的副窗或点击移除会销毁对应虚拟桌面，主连接断开后所有虚拟桌面自动移除。需要安装 Amyuni USB Mobile Monitor 驱动；已有其他用途的活动虚拟输出时只能打开已有屏幕，不会误删外部虚拟屏。

安卓控制端的操作面板顶部提供「退出 / 旋转 / 全屏」按钮；「旋转」弹出自动、横屏、竖屏选择。「虚拟桌面」面板列出主屏与虚拟桌面，可切换当前画面、新增虚拟桌面并选择分辨率、单独调整某个虚拟桌面分辨率以及移除最后创建的虚拟桌面。

顶部操作菜单和性能面板默认收起并停靠在窗口右上角，可点击展开或折叠，也可拖动到窗口内任意位置；展开方向会随停靠位置自动调整。

### 本机回环测试

在已解锁的测试桌面中，将 `HPPET_MEDIA_DLL` 设为本次构建的 hppet-media.dll 绝对路径，在 go 目录运行 `go test -count=1 -v -run '^TestScreenSession$' ./cmd/hppet-remote`。用 `HPPET_TEST_SCREEN_SESSION` 选择测试模式。

- `primary` 仅测试主屏。
- `1` 测试创建独立扩展屏、关闭副窗和主连接断开时的屏幕回收。
- `existing` 测试已存在的副屏在断开后仍保留。如果当前只有一块屏幕，测试会先准备一块额外的临时屏，并在测试结束时移除。

以上测试仅在本机回环传输桌面画面，使用临时随机密码，不保存画面，不发送键鼠操作。仅测试增减屏幕时可设置 `HPPET_TEST_EXTENSION=1` 运行 `TestTemporaryDisplay`。多屏测试会暂时改变系统的显示布局。

## 会话选项

- 首次连接和未单独调整的设备使用远程页的「默认画质」。设备卡片显示连接将使用的画质，点击直接连接。连接后在工具栏中调整画质，分辨率、帧率和码率立即生效，拖动码率滑块时松手提交，编码在下次连接时生效。组网设备按配置、设备名和 IP 保存，局域网设备按 IP 保存。
- 分辨率上限可选 720p、1080p（默认）、2K（2560×1440）、4K（3840×2160）。查看器在右上角展示实际分辨率、显示帧率、媒体 RTT、码率、丢包和编解码信息。组网连接类型随 EasyTier 节点路由更新。
- 默认使用 H.264。H.265 和 AV1 通过管道调用 `PATH` 中的 FFmpeg 软件编解码，安装包未附带 FFmpeg。被控端需要 `libx265` 或 `libaom-av1` 编码器，Windows 查看端需要 `hevc` 或 `libdav1d` 解码器。可用 `ffmpeg -encoders` 和 `ffmpeg -decoders` 检查。选用 H.265 或 AV1 前请确认双方支持相应的编解码器。安卓控制端连接时会探测本机解码器；若本机不支持所选编码或电脑缺少对应编码器，会自动改用可用的编码并按设备保存结果。
- 仅允许键鼠控制且被控端明确开启剪贴板传输时，控制端可主动发送或获取文字、文件。通过认证后的 TLS 信令分块传输，每块最多 16 KiB，只在本机管道传递文件路径。接收端为每批文件生成独立缓存目录。安卓只接受文字。
- Windows 隐私屏在本机创建黑色、不激活的置顶窗口，要求系统支持 WDA_EXCLUDEFROMCAPTURE。无法设置采集排除或注册 Ctrl+Alt+Shift+F11 紧急断开快捷键时会停止共享。断开后可按被控端设置请求 LockWorkStation。
- Windows 与 Linux 控制端可为支持的系统保存解锁密码。仅在系统确认解锁后，使用当前用户的 DPAPI 或 Linux 本机密钥加密并绑定设备记录、已验证的 OPAQUE 注册和系统账户。Linux 被控端只把密码交给 PAM；未启用高权限服务的 Windows 被控端把一次性凭据写入 `CryptProtectMemory` 保护的会话映射，由受管理员安装的 `hppet-unlock.dll` Credential Provider 在 LogonUI/Winlogon 中完成验证。启用高权限服务后，SYSTEM worker 可以直接在锁屏桌面发送输入，此时不再需要该系统密码注册流程；Credential Provider 路径作为普通权限回退保留。

## 许可证

本项目整体按 [GNU AGPL v3.0](../LICENSE)（AGPL-3.0-only）许可，远程进程 go/cmd/hppet-remote、原生组件 remote 及通信接口 go/internal/remote 均适用该许可。各第三方依赖保留其自己的许可，详见 [第三方声明](../THIRD_PARTY_NOTICES.md)。

upstream 初始取自 [LewisOrton/tailremote](https://github.com/LewisOrton/tailremote/tree/f35f2523b973c085f096e1505306072e11428e99) 的 TailRTC 和 Windows 主机媒体、输入子集；后续同步的提交与差异记录见 [upstream/UPSTREAM.md](upstream/UPSTREAM.md)。hppet 于 2026-12-23 增加接收 API、H.264 和 H.265 解包、AV1 分包与重组、丢包与拥塞反馈、ICE 控制端和本地与对端地址限制。同日扩展 TailRTC 的 H.264、HEVC、AV1 视频级别与 CaptureFit 采集限制，支持最高 4K 的协商和采集。Windows 采集使用当前交互桌面；高权限 SYSTEM worker 可跟随活动输入桌面进入 Winlogon（UAC/锁屏），普通权限 worker 仍不切换桌面。禁用 TailRemote 托盘桥接。原始声明保存在 [upstream/THIRD_PARTY_LICENSES.md](upstream/THIRD_PARTY_LICENSES.md)。

项目源码在 [HppDesk 仓库](https://github.com/xhaoh94/HppDesk) 按版本标签公开提供；修改版分发者需按 AGPL-3.0 保留许可、版权与修改声明，并向使用者提供对应源码。
