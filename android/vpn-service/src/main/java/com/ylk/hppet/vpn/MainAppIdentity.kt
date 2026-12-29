package com.hplusplus.hppdesk.vpn

import android.content.Context
import android.content.pm.PackageManager

/**
 * 主应用包标识。
 *
 * 正式包是 com.hplusplus.hppdesk，mygo Dev 构建会在末尾追加 .dev。
 * 两者共用固定的 CONNECT_VPN 权限，但所有跨包入口仍要求包名白名单和同签名，
 * 避免把 VPN 控制权限开放给任意同签名测试组件。
 */
object MainAppIdentity {
    const val RELEASE_PACKAGE = "com.hplusplus.hppdesk"
    const val DEV_PACKAGE = "com.hplusplus.hppdesk.dev"
    const val CONNECT_PERMISSION = "$RELEASE_PACKAGE.permission.CONNECT_VPN"

    private val candidates = arrayOf(DEV_PACKAGE, RELEASE_PACKAGE)

    fun isKnown(packageName: String?): Boolean = packageName != null && candidates.any { it == packageName }

    fun isTrusted(context: Context, packageName: String?): Boolean {
        val candidate = packageName ?: return false
        if (!isKnown(candidate)) return false
        return runCatching {
            context.packageManager.checkSignatures(
                context.packageName,
                candidate,
            ) == PackageManager.SIGNATURE_MATCH
        }.getOrDefault(false)
    }

    /** 返回当前已安装且与 VPN 服务同签名的主应用；Dev 优先，便于本地双包测试。 */
    fun installed(context: Context): String? = candidates.firstOrNull { packageName ->
        runCatching {
            context.packageManager.getPackageInfo(packageName, 0)
            isTrusted(context, packageName)
        }.getOrDefault(false)
    }

    fun senderIsTrusted(context: Context, uid: Int): Boolean =
        context.packageManager.getPackagesForUid(uid).orEmpty().any { isTrusted(context, it) }
}
