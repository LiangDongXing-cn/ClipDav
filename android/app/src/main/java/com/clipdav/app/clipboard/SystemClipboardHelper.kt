package com.clipdav.app.clipboard

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Handler
import android.os.Looper

class SystemClipboardHelper(context: Context) {

    private val appContext = context.applicationContext
    private val mainHandler = Handler(Looper.getMainLooper())

    private fun manager(): ClipboardManager? =
        appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager

    fun readTextForeground(): String? {
        val cm = manager() ?: return null
        val clip = cm.primaryClip ?: return null
        if (clip.itemCount == 0) return null
        return clip.getItemAt(0).coerceToText(appContext)?.toString()
    }

    fun writeText(text: String) {
        val writeBlock = Runnable {
            val cm = manager() ?: return@Runnable
            cm.setPrimaryClip(ClipData.newPlainText("ClipDav", text))
        }
        if (Looper.myLooper() == Looper.getMainLooper()) {
            writeBlock.run()
        } else {
            mainHandler.post(writeBlock)
        }
    }
}
