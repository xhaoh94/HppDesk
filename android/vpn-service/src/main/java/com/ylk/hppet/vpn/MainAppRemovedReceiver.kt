package com.hplusplus.hppdesk.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log

/** 主 App 被卸载时停止 VPN，避免留下一个还在跑的服务。 */
class MainAppRemovedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_PACKAGE_FULLY_REMOVED) return
        if (!MainAppIdentity.isKnown(intent.data?.schemeSpecificPart)) return
        Log.i(TAG, "main app removed, stopping vpn")
        EasyTierVpnService.instance?.stopVpn(deleteInstance = true)
        context.stopService(Intent(context, VpnBridgeService::class.java))
        UninstallNotifications.show(context)
    }

    companion object {
        private const val TAG = "hppet-vpn"

    }
}