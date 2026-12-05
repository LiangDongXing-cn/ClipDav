package com.clipdav.app.ui

import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import com.clipdav.app.R
import com.clipdav.app.clipboard.SystemClipboardHelper
import com.clipdav.app.service.ClipSyncForegroundService

/**
 * Fallback invisible activity used when clicking "发送剪贴板" in the status-bar notification
 * or Quick Settings tile on devices without active Shizuku. Acquires window focus briefly to
 * read the system clipboard legally on Android 10+, forwards the text to the foreground service,
 * and finishes immediately.
 */
class TransparentClipActivity : AppCompatActivity() {

    private var handled = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || handled) return
        handled = true

        val text = SystemClipboardHelper(this).readTextForeground()
        if (!text.isNullOrEmpty()) {
            val intent = Intent(this, ClipSyncForegroundService::class.java)
                .setAction(ClipSyncForegroundService.ACTION_UPLOAD_TEXT)
                .putExtra(ClipSyncForegroundService.EXTRA_TEXT, text)
            ContextCompat.startForegroundService(this, intent)
            Toast.makeText(this, R.string.toast_clip_sent, Toast.LENGTH_SHORT).show()
        } else {
            Toast.makeText(this, R.string.toast_clip_empty, Toast.LENGTH_SHORT).show()
        }
        finish()
        overridePendingTransition(0, 0)
    }
}
