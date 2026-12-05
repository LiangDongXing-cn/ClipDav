package com.clipdav.app.service

import android.content.Intent
import android.os.Build
import android.service.quicksettings.TileService
import com.clipdav.app.ui.TransparentClipActivity

class ClipQuickTileService : TileService() {
    override fun onClick() {
        super.onClick()
        val intent = Intent(this, TransparentClipActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val pi = android.app.PendingIntent.getActivity(
                this,
                20,
                intent,
                android.app.PendingIntent.FLAG_UPDATE_CURRENT or android.app.PendingIntent.FLAG_IMMUTABLE
            )
            startActivityAndCollapse(pi)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }
}
