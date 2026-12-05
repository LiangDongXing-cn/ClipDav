package com.clipdav.app.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.clipdav.app.config.AppConfig

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        if (action != Intent.ACTION_BOOT_COMPLETED && action != Intent.ACTION_MY_PACKAGE_REPLACED) {
            return
        }
        val cfg = AppConfig.load(context)
        if (cfg.autoStartOnBoot && cfg.serviceEnabled && cfg.isConfigured()) {
            ClipSyncForegroundService.start(context)
        }
    }
}
