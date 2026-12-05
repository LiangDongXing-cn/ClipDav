package com.clipdav.app.service

import android.accessibilityservice.AccessibilityService
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.accessibility.AccessibilityEvent
import androidx.core.content.ContextCompat
import com.clipdav.app.clipboard.OverlayClipboardReader

/**
 * Listens for copy-related UI events / app switches without any third-party app and
 * triggers a 1x1 transparent overlay clipboard read when Shizuku is not active.
 */
class ClipAccessibilityService : AccessibilityService() {

    private val handler = Handler(Looper.getMainLooper())
    private var pendingCheck: Runnable? = null
    private var lastTriggerAtMs: Long = 0

    override fun onServiceConnected() {
        super.onServiceConnected()
        isRunning = true
    }

    override fun onUnbind(intent: Intent?): Boolean {
        isRunning = false
        cancelPending()
        return super.onUnbind(intent)
    }

    override fun onDestroy() {
        isRunning = false
        cancelPending()
        super.onDestroy()
    }

    override fun onInterrupt() {
        cancelPending()
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event == null) return
        val snapshot = ClipSyncForegroundService.latestSnapshot
        if (!snapshot.running || snapshot.paused || snapshot.shizukuActive) return
        if (!Settings.canDrawOverlays(this)) return

        val pkg = event.packageName?.toString()?.lowercase().orEmpty()
        if (pkg.isEmpty() || pkg == packageName.lowercase()) return
        if (isInputMethodPackage(pkg)) return

        val delayMs = when (event.eventType) {
            AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED -> {
                if (containsCopyKeyword(event)) 120L else return
            }
            AccessibilityEvent.TYPE_VIEW_CLICKED -> {
                if (containsCopyKeyword(event)) 180L else return
            }
            AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED -> 260L
            else -> return
        }

        val now = System.currentTimeMillis()
        if (now - lastTriggerAtMs < 650L) return

        cancelPending()
        val task = Runnable {
            lastTriggerAtMs = System.currentTimeMillis()
            OverlayClipboardReader.readOnce(this) { text ->
                if (!text.isNullOrEmpty()) {
                    val intent = Intent(this, ClipSyncForegroundService::class.java)
                        .setAction(ClipSyncForegroundService.ACTION_AUTO_CLIP_TEXT)
                        .putExtra(ClipSyncForegroundService.EXTRA_TEXT, text)
                    ContextCompat.startForegroundService(this, intent)
                }
            }
        }
        pendingCheck = task
        handler.postDelayed(task, delayMs)
    }

    private fun cancelPending() {
        pendingCheck?.let { handler.removeCallbacks(it) }
        pendingCheck = null
    }

    private fun containsCopyKeyword(event: AccessibilityEvent): Boolean {
        val desc = event.contentDescription?.toString().orEmpty()
        val joined = buildString {
            append(desc)
            for (cs in event.text) {
                append(' ').append(cs)
            }
        }.lowercase()
        if (joined.isBlank()) return false
        return joined.contains("复制") ||
            joined.contains("拷贝") ||
            joined.contains("copy") ||
            joined.contains("copied") ||
            joined.contains("clipboard")
    }

    private fun isInputMethodPackage(pkg: String): Boolean {
        return pkg.contains("inputmethod") ||
            pkg.contains(".ime") ||
            pkg.contains("gboard") ||
            pkg.contains("wetype") ||
            pkg.contains("sogou") ||
            pkg.contains("baidu.input") ||
            pkg.contains("iflytek")
    }

    companion object {
        @Volatile
        var isRunning: Boolean = false
            private set
    }
}
