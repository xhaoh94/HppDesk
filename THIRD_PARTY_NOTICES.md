# 第三方组件声明

本项目整体按 [GNU Affero General Public License v3.0](LICENSE)（AGPL-3.0-only）许可发布，源码可在 [HppDesk 仓库](https://github.com/xhaoh94/HppDesk) 对应版本获取。下列第三方组件保留各自许可证。

## Windows、Linux 和 Android 远程桌面组件

- [TailRemote](https://github.com/LewisOrton/tailremote/tree/f35f2523b973c085f096e1505306072e11428e99) 的 TailRTC、Windows 采集、编码和输入部分，以及 Linux 软件编码、键码表和 Wayland 协议定义采用 [GNU AGPL v3.0](remote/upstream/LICENSE)。hppet 对接收端、网络范围、桌面权限和进程通信进行了修改。详见 [组件说明](remote/README.md) 和 [上游声明](remote/upstream/THIRD_PARTY_LICENSES.md)。
- [Mbed TLS 3.6.4](https://github.com/Mbed-TLS/mbedtls/releases/tag/mbedtls-3.6.4) 以 Apache-2.0 许可静态链接到 Windows 的 hppet-media.dll、Linux Dev 的 hppet-remote 和 Android 的 libhppetremote.so。
- [bytemare/opaque v0.18.0](https://github.com/bytemare/opaque/tree/v0.18.0) 采用 MIT 许可，用于本机注册与固定密码认证。其上游说明该实现尚未经过独立审计。
- [MyGO](https://github.com/egoist/mygo) v1.0.0-beta.14 采用 MIT 许可。
- H.265 和 AV1 可选用系统安装的 [FFmpeg](https://ffmpeg.org/legal.html) 及其编解码器。远程组件通过子进程管道调用，安装包未附带 FFmpeg。
- [Linux Dev 被控组件](remote/linux/README.md) 使用系统的 libwayland-client、libsystemd 和 x264 或 OpenH264。可选系统解锁使用系统的 Linux-PAM。剪贴板使用 [wlr-protocols](https://github.com/swaywm/wlr-protocols/blob/master/unstable/wlr-data-control-unstable-v1.xml) 的 data-control 定义，Wayland 协议 XML 保留上游授权声明。
- [Android 接收进程](remote/android/README.md) 通过 cgo 调用 TailRTC，使用 AGPL-3.0 的 TailRemote 代码。

## EasyTier

- 项目主页：https://github.com/EasyTier/EasyTier
- 使用版本：由 EasyTier v2.7.2 分叉的 [EasyTier-fastp2p](https://github.com/xhaoh94/EasyTier-fastp2p) 定制版（内嵌版本标记 `v2.7.2-fastp2p`，Windows / Linux 桌面端分别为 `v2.7.2-fastp2p-win` / `v2.7.2-fastp2p-linux`），用于 Windows、Linux 与 Android
- 许可证：GNU Lesser General Public License v3.0（LGPL-3.0）
- 使用方式：Windows 与 Linux 内嵌 `easytier-core` / `easytier-cli` 并启动 `easytier-core`（Windows 同时附带 `Packet.dll`、`wintun.dll`、`WinDivert64.sys`），Android 通过 `libeasytier_android_jni.so` 动态加载。使用修改后的 fork 源码，主要改动包括 FastP2P 连接与打洞优化以及 Android 实例事件订阅。
- 源码获取：[EasyTier-fastp2p](https://github.com/xhaoh94/EasyTier-fastp2p)（上游：https://github.com/EasyTier/EasyTier/tree/v2.7.2）
- 许可证全文：https://www.gnu.org/licenses/lgpl-3.0.txt

EasyTier 内核由 fork 中的 `easytier` 和 `easytier-contrib/easytier-android-jni` 等 crate 构建；JNI 相关代码和构建脚本可在 fork 仓库获取。
如需替换或重新链接内核，可将自行构建的 `easytier-core`、`easytier-cli`、Windows 随附文件或 `libeasytier_android_jni.so` 放入
`go/internal/core/embedded/` 对应目录后重新打包。独立 FFI 构建产物见
[xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel)。
