package com.clipdav.app.service

import android.accessibilityservice.AccessibilityService
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityWindowInfo
import androidx.core.content.ContextCompat
import com.clipdav.app.clipboard.OverlayClipboardReader
import com.clipdav.app.config.AppConfig

/**
 * Listens for copy events and app switches to capture clipboard changes via a brief
 * transparent overlay window, while never stealing focus when an input box or input
 * method (IME) is active or recently interacted with.
 */
class ClipAccessibilityService : AccessibilityService() {

    private val handler = Handler(Looper.getMainLooper())
    private var pendingCheck: Runnable? = null
    private var lastTriggerAtMs: Long = 0
    private var lastForegroundPackage: String = ""
    private var pendingReadAfterImeClose: Boolean = false
    private var lastReviveAtMs: Long = 0
    private var lastInputInteractionAtMs: Long = 0
    private var lastImeSeenAtMs: Long = 0

    override fun onServiceConnected() {
        super.onServiceConnected()
        isRunning = true
        ensureSyncServiceRunning()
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
        ensureSyncServiceRunning()
        val snapshot = ClipSyncForegroundService.latestSnapshot
        if (!snapshot.running || snapshot.paused) return
        if (!Settings.canDrawOverlays(this)) return

        if (event.eventType == AccessibilityEvent.TYPE_WINDOWS_CHANGED) {
            if (isInputMethodVisible()) {
                lastImeSeenAtMs = System.currentTimeMillis()
                cancelPending()
                return
            }
            if (pendingReadAfterImeClose) {
                if (System.currentTimeMillis() - lastInputInteractionAtMs < 1_800L) {
                    return
                }
                pendingReadAfterImeClose = false
                scheduleCapture(650L)
            }
            return
        }

        val pkg = event.packageName?.toString()?.lowercase().orEmpty()
        if (pkg.isEmpty() || pkg == packageName.lowercase()) return
        if (isInputMethodPackage(pkg)) {
            lastImeSeenAtMs = System.currentTimeMillis()
            cancelPending()
            return
        }

        when (event.eventType) {
            AccessibilityEvent.TYPE_VIEW_FOCUSED -> {
                if (isEditableClass(event)) {
                    lastInputInteractionAtMs = System.currentTimeMillis()
                    cancelPending()
                }
            }
            AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED -> {
                if (!containsCopyKeyword(event)) return
                if (isInputMethodOrInputBusy()) {
                    pendingReadAfterImeClose = true
                    return
                }
                scheduleCapture(140L)
            }
            AccessibilityEvent.TYPE_VIEW_CLICKED -> {
                val hasCopy = containsCopyKeyword(event)
                if (isEditableClass(event) && !hasCopy) {
                    lastInputInteractionAtMs = System.currentTimeMillis()
                    cancelPending()
                    return
                }
                if (!hasCopy) return
                if (isInputMethodOrInputBusy()) {
                    pendingReadAfterImeClose = true
                    return
                }
                scheduleCapture(180L)
            }
            AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED -> {
                if (isTransientSystemPackage(pkg) || pkg == lastForegroundPackage) return
                lastForegroundPackage = pkg
                if (isInputMethodOrInputBusy()) {
                    pendingReadAfterImeClose = true
                    return
                }
                scheduleCapture(450L)
            }
        }
    }

    private fun ensureSyncServiceRunning() {
        if (ClipSyncForegroundService.latestSnapshot.running) return
        val now = System.currentTimeMillis()
        if (now - lastReviveAtMs < 15_000L) return
        val cfg = AppConfig.load(this)
        if (cfg.serviceEnabled && cfg.isConfigured()) {
            lastReviveAtMs = now
            try {
                ClipSyncForegroundService.start(this)
            } catch (_: Throwable) {
            }
        }
    }

    private fun scheduleCapture(delayMs: Long) {
        val now = System.currentTimeMillis()
        if (now - lastTriggerAtMs < 700L) return

        cancelPending()
        val task = Runnable {
            // Re-check right before creating the overlay in case an input box or IME became active.
            if (isInputMethodOrInputBusy()) {
                pendingReadAfterImeClose = true
                return@Runnable
            }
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

    private fun isInputMethodOrInputBusy(): Boolean {
        val now = System.currentTimeMillis()
        if (isInputMethodVisible()) {
            lastImeSeenAtMs = now
            return true
        }
        if (now - lastInputInteractionAtMs < 1_800L) return true
        if (now - lastImeSeenAtMs < 600L) return true
        return false
    }

    private fun isInputMethodVisible(): Boolean {
        return try {
            windows?.any { it.type == AccessibilityWindowInfo.TYPE_INPUT_METHOD } == true
        } catch (_: Throwable) {
            false
        }
    }

    private fun isEditableClass(event: AccessibilityEvent): Boolean {
        val cls = event.className?.toString()?.lowercase().orEmpty()
        if (cls.isEmpty()) return false
        return cls.contains("edittext") ||
            cls.contains("autocompletetextview") ||
            cls.contains("searchview") ||
            cls.contains("textinput") ||
            cls.contains("richeditor") ||
            cls.contains("inputview")
    }

    private fun isTransientSystemPackage(pkg: String): Boolean {
        return pkg == "com.android.systemui" ||
            pkg == "com.miui.home" ||
            pkg == "com.android.launcher" ||
            pkg == "com.android.launcher3" ||
            pkg == "com.google.android.apps.nexuslauncher" ||
            pkg == "com.miui.securitycenter" ||
            pkg.contains("screenshot")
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
