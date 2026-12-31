# TailRemote 上游同步记录

HppDesk 直接以源码拷贝（vendored）方式维护 TailRemote 的 TailRTC、Windows 主机媒体/输入和 Linux 软件编码子集，构建不依赖子模块。

- 上游仓库：`https://github.com/LewisOrton/tailremote`
- 初始导入基线：`f35f2523b973c085f096e1505306072e11428e99`（v2.4.0+2）
- 最近审阅的上游快照：`aeb64bb`（v2.5.1，2026-12-27）

## 已同步的上游提交

以下提交已按 HppDesk 的差异进行同步，并保留 HppDesk 自有扩展：

- `52a9bad` Windows 异步 MFT 流切换后等待下一次输出，修复 Intel QSV 等硬件编码器启动失败回退软件编码。
- `c670f89`、`485451f`、`5bdfc58`、`11c39cf` TailRTC BWE 延迟、丢包、速率控制重构，以及空闲恢复和拥塞退避修复；同时移除上游已淘汰的 `test_bwe_chaos.c`。
- `e1e7339` Windows NumLock 改为非扩展扫描码 `0x45`；只摘取此映射修复，未同步上游数位笔改动。
- `524a712` SCTP ABORT 的 Verification Tag、T 位与关联状态校验；保留 HppDesk 自定义 `mouse` 通道状态清理，并更新本地 `test_sctp.c` 断言为 RFC 9260 语义。
- `1d443e2` RTCP SR 时间戳单调保护；在发送器结构中补充上游的 clock 字段，暂未接入 media clock API。

## 明确保持的 HppDesk 差异

- 输入协议 `0x09` 在 HppDesk 中是相对鼠标移动；上游同 opcode 已用于数位笔，因此不能整文件覆盖 `windows/host/rtc/Input.cpp`，也不能直接引入 `windows/host/input/Stylus.*`。
- `windows/host/media/WgcTrayBridge.cpp` 在 HppDesk 中为空实现，不使用 TailRemote 托盘桥接；上游相关修改不适用。
- 已同步上游 `DesktopSync.h` 的完整 `syncThreadInputDesktopDetailed` 与 `RtcMedia.cpp` 的桌面切换重试逻辑；SYSTEM worker 可跟随输入桌面进入 Winlogon（UAC/锁屏）并采集输入。普通权限回退 worker 仍由 `bridge.cpp` 的 `desktop()` 拦截锁屏/安全桌面，并保留 Credential Provider 解锁交接。
- `bridge.cpp` 的软件采集路径在 SYSTEM worker 下会同步当前线程桌面；仍未同步上游 `MediaClock.h`、`maxSize` 动态缩放和 `resizeOutput` 等后续媒体时钟/实时缩放改动。
- 虚拟屏使用 HppDesk 自有的 Windows Amyuni / Linux VMware 方案，不使用上游 Virtual-Display-Driver。
- TailRTC 传输默认按 `bind_ipv4` / `peer_ipv4` 固定为单 IPv4 对端，不启用 Tailscale 专用过滤，也不同步 Tailscale IPv6 SDP 候选。
- 新增 `tailrtc/src/receiver.c` 查看端接收、AV1 打包解包、H.265/AV1 接收与 `mouse` 不可靠有序通道、本地/对端地址校验等 HppDesk 扩展。

## 尚未同步的候选改动

- `207b2a3`、`9b6e46e`：TailRTC Windows I/O 事件与高精度定时器、SCTP 超时/SACK 时机和接收乱序缓冲重写。价值较高，但与上述查看端、地址限制和 `mouse` 通道改动重叠，需要单独移植并做完整回归。
- `79e505e`、`d445749`、`62beed9`、`94b95cf` 等音频/媒体时钟和音频连续性改动：HppDesk 已有自有系统音频通道，尚未接入上游媒体时钟与音频连续性机制。
- `df17a95`、`7337215` 数位笔协议、`e5e695d` 实时缩放/DesktopColor 缓存、`9b89381` 虚拟屏策略、Linux HDR/VAAPI/NVENC、macOS/Web/Tailscale Hub/CLI 等：与 HppDesk 当前功能或协议不匹配。

## 校验记录

- 2026-12-29：Windows 原生 CTest 13/13 通过；Go 回归测试（`internal/app`、`internal/core`、`internal/remote`、`internal/phone`、`internal/platform`、`cmd/hppet-remote`）通过。
- 2026-12-31：同步 `DesktopSync.h` 完整桌面切换实现并在 `RtcMedia.cpp` 恢复安全桌面重试；Windows 原生 CTest 13/13 通过，Go 服务/远程/文件传输测试通过。新增 `HppDeskRemote` LocalSystem 服务与交互式 SYSTEM worker，保留普通权限回退。
- 触发 GitHub Actions 前，如需再次验证，请先更新本记录。
