package com.clipdav.app.clipboard

import android.annotation.SuppressLint
import android.content.ClipData
import android.os.Build
import android.os.IBinder
import android.os.IInterface
import kotlin.system.exitProcess

/**
 * Runs inside Shizuku's privileged shell process (UID 2000) to read/write the system
 * clipboard in the background on Android 10+.
 */
class ShizukuClipboardUserService : IClipboardBridge.Stub() {

    override fun destroy() {
        exitProcess(0)
    }

    override fun getPrimaryClipText(): String? {
        return try {
            val clipboard = getIClipboard() ?: return null
            val clipData = invokeGetPrimaryClip(clipboard) ?: return null
            if (clipData.itemCount > 0) {
                clipData.getItemAt(0).text?.toString()
            } else {
                null
            }
        } catch (_: Throwable) {
            null
        }
    }

    override fun setPrimaryClipText(text: String?): Boolean {
        if (text == null) return false
        return try {
            val clipboard = getIClipboard() ?: return false
            val clip = ClipData.newPlainText("ClipDav", text)
            invokeSetPrimaryClip(clipboard, clip)
        } catch (_: Throwable) {
            false
        }
    }

    @SuppressLint("PrivateApi")
    private fun getIClipboard(): IInterface? {
        val serviceManager = Class.forName("android.os.ServiceManager")
        val getService = serviceManager.getMethod("getService", String::class.java)
        val binder = getService.invoke(null, "clipboard") as? IBinder ?: return null
        val stubClass = Class.forName("android.content.IClipboard\$Stub")
        val asInterface = stubClass.getMethod("asInterface", IBinder::class.java)
        return asInterface.invoke(null, binder) as? IInterface
    }

    private fun invokeGetPrimaryClip(clipboard: IInterface): ClipData? {
        val pkg = "com.android.shell"
        val userId = 0
        val methods = clipboard.javaClass.methods.filter { it.name == "getPrimaryClip" }
        for (m in methods) {
            val params = m.parameterTypes
            val args = buildClipboardArgs(params, null, pkg, userId) ?: continue
            try {
                return m.invoke(clipboard, *args) as? ClipData
            } catch (_: Throwable) {
                // Try next overloaded signature across Android 10..15+
            }
        }
        return null
    }

    private fun invokeSetPrimaryClip(clipboard: IInterface, clip: ClipData): Boolean {
        val pkg = "com.android.shell"
        val userId = 0
        val methods = clipboard.javaClass.methods.filter { it.name == "setPrimaryClip" }
        for (m in methods) {
            val params = m.parameterTypes
            val args = buildClipboardArgs(params, clip, pkg, userId) ?: continue
            try {
                m.invoke(clipboard, *args)
                return true
            } catch (_: Throwable) {
                // Try next signature
            }
        }
        return false
    }

    /**
     * Maps varying Android 10..15+ IClipboard parameter signatures:
     * - getPrimaryClip(String pkg, int userId)
     * - getPrimaryClip(String pkg, String attributionTag, int userId)
     * - getPrimaryClip(String pkg, String attributionTag, int userId, int deviceId)
     * - setPrimaryClip(ClipData, String pkg, int userId)
     * - setPrimaryClip(ClipData, String pkg, String attributionTag, int userId, int deviceId)
     */
    private fun buildClipboardArgs(
        params: Array<Class<*>>,
        clipData: ClipData?,
        pkg: String,
        userId: Int
    ): Array<Any?>? {
        val args = arrayOfNulls<Any?>(params.size)
        var idx = 0
        if (clipData != null) {
            if (params.isEmpty() || params[0] != ClipData::class.java) return null
            args[0] = clipData
            idx = 1
        }
        var stringCount = 0
        var intCount = 0
        while (idx < params.size) {
            when (params[idx]) {
                String::class.java -> {
                    args[idx] = if (stringCount == 0) pkg else null
                    stringCount++
                }
                Int::class.javaPrimitiveType, Int::class.java -> {
                    // First int is userId (0); second int on Android 14+ is deviceId (0 = default display/device)
                    args[idx] = if (intCount == 0) userId else 0
                    intCount++
                }
                else -> {
                    // Optional Bundle or unknown arg in newer OEM ROMs
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE && !params[idx].isPrimitive) {
                        args[idx] = null
                    } else {
                        return null
                    }
                }
            }
            idx++
        }
        return args
    }
}
