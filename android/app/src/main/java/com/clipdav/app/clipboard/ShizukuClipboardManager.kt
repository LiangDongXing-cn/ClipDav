package com.clipdav.app.clipboard

import android.content.ComponentName
import android.content.Context
import android.content.ServiceConnection
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.os.IBinder
import rikka.shizuku.Shizuku

class ShizukuClipboardManager(private val context: Context) {

    @Volatile
    private var bridge: IClipboardBridge? = null

    @Volatile
    private var bound: Boolean = false

    private val userServiceArgs by lazy {
        Shizuku.UserServiceArgs(
            ComponentName(context.packageName, ShizukuClipboardUserService::class.java.name)
        )
            .daemon(false)
            .processNameSuffix("shizuku")
            .debuggable((context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0)
            .version(1)
    }

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, service: IBinder?) {
            bridge = if (service != null && service.pingBinder()) {
                IClipboardBridge.Stub.asInterface(service)
            } else {
                null
            }
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            bridge = null
            bound = false
        }
    }

    fun isShizukuRunning(): Boolean = try {
        Shizuku.pingBinder()
    } catch (_: Throwable) {
        false
    }

    fun hasPermission(): Boolean = try {
        isShizukuRunning() && !Shizuku.isPreV11() &&
            Shizuku.checkSelfPermission() == PackageManager.PERMISSION_GRANTED
    } catch (_: Throwable) {
        false
    }

    fun requestPermission(requestCode: Int) {
        if (isShizukuRunning() && !Shizuku.isPreV11()) {
            Shizuku.requestPermission(requestCode)
        }
    }

    fun isReady(): Boolean = bridge != null && (bridge?.asBinder()?.pingBinder() == true)

    fun ensureBound(): Boolean {
        if (isReady()) return true
        if (!hasPermission()) return false
        return try {
            if (!bound) {
                Shizuku.bindUserService(userServiceArgs, connection)
                bound = true
            }
            isReady()
        } catch (_: Throwable) {
            false
        }
    }

    fun readText(): String? {
        if (!ensureBound()) return null
        return try {
            bridge?.primaryClipText
        } catch (_: Throwable) {
            bridge = null
            bound = false
            null
        }
    }

    fun unbind() {
        try {
            if (bound) {
                Shizuku.unbindUserService(userServiceArgs, connection, true)
            }
        } catch (_: Throwable) {
        } finally {
            bridge = null
            bound = false
        }
    }
}
