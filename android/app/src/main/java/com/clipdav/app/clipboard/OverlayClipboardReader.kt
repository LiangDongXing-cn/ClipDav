package com.clipdav.app.clipboard

import android.content.Context
import android.graphics.PixelFormat
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.view.ViewTreeObserver
import android.view.WindowManager
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Reads the system clipboard in the background on Android 10+ without Shizuku/Root by
 * briefly displaying a 1x1 transparent overlay window that acquires focus for ~50ms.
 */
object OverlayClipboardReader {

    private val mainHandler = Handler(Looper.getMainLooper())
    private val inFlight = AtomicBoolean(false)

    fun readOnce(context: Context, onResult: (String?) -> Unit) {
        val appContext = context.applicationContext
        if (!Settings.canDrawOverlays(appContext)) {
            onResult(null)
            return
        }
        if (!inFlight.compareAndSet(false, true)) {
            return
        }

        mainHandler.post {
            val wm = appContext.getSystemService(Context.WINDOW_SERVICE) as? WindowManager
            if (wm == null) {
                inFlight.set(false)
                onResult(null)
                return@post
            }

            val view = View(appContext).apply {
                alpha = 0f
                isFocusable = true
                isFocusableInTouchMode = true
            }

            val params = WindowManager.LayoutParams(
                0,
                0,
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
                WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
                    WindowManager.LayoutParams.FLAG_LAYOUT_NO_LIMITS or
                    WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM,
                PixelFormat.TRANSLUCENT
            ).apply {
                gravity = Gravity.TOP or Gravity.START
                x = 0
                y = 0
                softInputMode = WindowManager.LayoutParams.SOFT_INPUT_STATE_UNCHANGED
            }

            val completed = AtomicBoolean(false)
            lateinit var focusListener: ViewTreeObserver.OnWindowFocusChangeListener

            fun finishCapture() {
                if (!completed.compareAndSet(false, true)) return
                val text = try {
                    SystemClipboardHelper(appContext).readTextForeground()
                } catch (_: Throwable) {
                    null
                }
                try {
                    view.viewTreeObserver.removeOnWindowFocusChangeListener(focusListener)
                } catch (_: Throwable) {
                }
                try {
                    wm.removeViewImmediate(view)
                } catch (_: Throwable) {
                }
                inFlight.set(false)
                onResult(text)
            }

            focusListener = ViewTreeObserver.OnWindowFocusChangeListener { hasFocus ->
                if (hasFocus) {
                    mainHandler.post { finishCapture() }
                }
            }

            try {
                view.viewTreeObserver.addOnWindowFocusChangeListener(focusListener)
                wm.addView(view, params)
                view.requestFocus()
                // Fallback for OEM ROMs that delay or skip OnWindowFocusChangeListener.
                mainHandler.postDelayed({ finishCapture() }, 140L)
                // Hard safety timeout so a 1px window can never stay attached.
                mainHandler.postDelayed({ finishCapture() }, 350L)
            } catch (_: Throwable) {
                try {
                    wm.removeViewImmediate(view)
                } catch (_: Throwable) {
                }
                inFlight.set(false)
                if (completed.compareAndSet(false, true)) {
                    onResult(null)
                }
            }
        }
    }
}
