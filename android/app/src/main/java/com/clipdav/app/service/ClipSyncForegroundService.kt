package com.clipdav.app.service

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import com.clipdav.app.R
import com.clipdav.app.clipboard.SystemClipboardHelper
import com.clipdav.app.config.AppConfig
import com.clipdav.app.sync.AndroidSyncEngine
import com.clipdav.app.sync.SyncStatusSnapshot
import com.clipdav.app.ui.MainActivity
import com.clipdav.app.ui.TransparentClipActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

class ClipSyncForegroundService : Service() {

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private lateinit var systemClipboard: SystemClipboardHelper
    private lateinit var engine: AndroidSyncEngine

    private var screenReceiver: BroadcastReceiver? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    override fun onCreate() {
        super.onCreate()
        createNotificationChannel()

        systemClipboard = SystemClipboardHelper(this)
        engine = AndroidSyncEngine(
            context = this,
            systemClipboard = systemClipboard,
            onStatusChanged = { snapshot ->
                _statusFlow.value = snapshot
                updateNotification(snapshot)
            }
        )

        val startingSnapshot = SyncStatusSnapshot(running = true, summary = "启动中")
        _statusFlow.value = startingSnapshot
        val initial = buildNotification(startingSnapshot)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(
                NOTIFICATION_ID,
                initial,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            )
        } else {
            startForeground(NOTIFICATION_ID, initial)
        }

        registerScreenReceiver()
        registerNetworkCallback()
        engine.start(serviceScope)
        activeInstance = this
        AppConfig.setServiceEnabled(this, true)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START, null -> {
                if (!engine.isRunning()) {
                    engine.start(serviceScope)
                } else {
                    engine.refreshStatus()
                }
            }
            ACTION_PULL_NOW -> {
                serviceScope.launch(Dispatchers.IO) {
                    engine.pullOnce()
                }
            }
            ACTION_TOGGLE_PAUSE -> {
                engine.setPaused(!engine.isPaused())
            }
            ACTION_UPLOAD_TEXT -> {
                val text = intent.getStringExtra(EXTRA_TEXT).orEmpty()
                if (text.isNotEmpty()) {
                    serviceScope.launch(Dispatchers.IO) {
                        engine.uploadTextNow(text)
                    }
                }
            }
            ACTION_AUTO_CLIP_TEXT -> {
                val text = intent.getStringExtra(EXTRA_TEXT).orEmpty()
                if (text.isNotEmpty()) {
                    serviceScope.launch(Dispatchers.IO) {
                        engine.onAutoCapturedText(text)
                    }
                }
            }
            ACTION_RELOAD_CONFIG -> {
                engine.reloadConfig()
            }
            ACTION_STOP_SERVICE -> {
                AppConfig.setServiceEnabled(this, false)
                stopSelf()
                return START_NOT_STICKY
            }
        }
        return START_STICKY
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        val cfg = AppConfig.load(this)
        if (cfg.serviceEnabled && cfg.isConfigured()) {
            try {
                start(applicationContext)
            } catch (_: Throwable) {
            }
        }
        super.onTaskRemoved(rootIntent)
    }

    fun submitAutoCapturedText(text: String) {
        if (text.isEmpty()) return
        serviceScope.launch(Dispatchers.IO) {
            engine.onAutoCapturedText(text)
        }
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf(startId)
    }

    override fun onDestroy() {
        if (activeInstance === this) {
            activeInstance = null
        }
        unregisterScreenReceiver()
        unregisterNetworkCallback()
        engine.stop()
        serviceScope.cancel()
        _statusFlow.value = SyncStatusSnapshot(running = false, summary = "已停止")
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun registerScreenReceiver() {
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(Intent.ACTION_USER_PRESENT)
        }
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context?, intent: Intent?) {
                when (intent?.action) {
                    Intent.ACTION_SCREEN_OFF -> engine.setScreenInteractive(false)
                    Intent.ACTION_SCREEN_ON, Intent.ACTION_USER_PRESENT -> {
                        engine.setScreenInteractive(true)
                        serviceScope.launch(Dispatchers.IO) {
                            engine.pullOnce()
                        }
                    }
                }
            }
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            registerReceiver(receiver, filter)
        }
        screenReceiver = receiver
    }

    private fun unregisterScreenReceiver() {
        screenReceiver?.let {
            try {
                unregisterReceiver(it)
            } catch (_: Throwable) {
            }
        }
        screenReceiver = null
    }

    private fun registerNetworkCallback() {
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                serviceScope.launch(Dispatchers.IO) {
                    engine.pullOnce()
                }
            }
        }
        try {
            cm.registerDefaultNetworkCallback(cb)
            networkCallback = cb
        } catch (_: Throwable) {
        }
    }

    private fun unregisterNetworkCallback() {
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
        networkCallback?.let {
            try {
                cm.unregisterNetworkCallback(it)
            } catch (_: Throwable) {
            }
        }
        networkCallback = null
    }

    private fun createNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                getString(R.string.notification_channel_name),
                NotificationManager.IMPORTANCE_LOW
            ).apply {
                description = getString(R.string.notification_channel_desc)
                setShowBadge(false)
            }
            val nm = getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(channel)
        }
    }

    private fun updateNotification(snapshot: SyncStatusSnapshot) {
        val nm = getSystemService(NotificationManager::class.java) ?: return
        nm.notify(NOTIFICATION_ID, buildNotification(snapshot))
    }

    private fun buildNotification(snapshot: SyncStatusSnapshot): Notification {
        val openMainPi = PendingIntent.getActivity(
            this,
            10,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val sendClipPi = PendingIntent.getActivity(
            this,
            11,
            Intent(this, TransparentClipActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val pullNowPi = PendingIntent.getService(
            this,
            12,
            Intent(this, ClipSyncForegroundService::class.java).setAction(ACTION_PULL_NOW),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val pausePi = PendingIntent.getService(
            this,
            13,
            Intent(this, ClipSyncForegroundService::class.java).setAction(ACTION_TOGGLE_PAUSE),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val title = "ClipDav · ${snapshot.summary}"
        val content = if (snapshot.preview.isNotEmpty()) {
            snapshot.preview
        } else if (snapshot.accessibilityAutoActive) {
            "自动同步"
        } else {
            "手动同步"
        }

        val pauseLabel = if (snapshot.paused) {
            getString(R.string.action_resume)
        } else {
            getString(R.string.action_pause)
        }

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_clipdav_notification)
            .setContentTitle(title)
            .setContentText(content)
            .setContentIntent(openMainPi)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .addAction(0, getString(R.string.action_send_clip), sendClipPi)
            .addAction(0, getString(R.string.action_pull_now), pullNowPi)
            .addAction(0, pauseLabel, pausePi)
            .build()
    }

    companion object {
        private const val CHANNEL_ID = "clipdav_sync_channel"
        private const val NOTIFICATION_ID = 1001

        const val ACTION_START = "com.clipdav.app.action.START"
        const val ACTION_STOP_SERVICE = "com.clipdav.app.action.STOP"
        const val ACTION_PULL_NOW = "com.clipdav.app.action.PULL_NOW"
        const val ACTION_TOGGLE_PAUSE = "com.clipdav.app.action.TOGGLE_PAUSE"
        const val ACTION_UPLOAD_TEXT = "com.clipdav.app.action.UPLOAD_TEXT"
        const val ACTION_AUTO_CLIP_TEXT = "com.clipdav.app.action.AUTO_CLIP_TEXT"
        const val ACTION_RELOAD_CONFIG = "com.clipdav.app.action.RELOAD_CONFIG"
        const val EXTRA_TEXT = "extra_text"

        private val _statusFlow = MutableStateFlow(SyncStatusSnapshot())
        val statusFlow: StateFlow<SyncStatusSnapshot> = _statusFlow.asStateFlow()
        val latestSnapshot: SyncStatusSnapshot
            get() = _statusFlow.value

        @Volatile
        private var activeInstance: ClipSyncForegroundService? = null

        fun submitAutoCapturedText(context: Context, text: String): Boolean {
            if (text.isEmpty()) return false
            val svc = activeInstance
            if (svc != null) {
                svc.submitAutoCapturedText(text)
                return true
            }
            return try {
                val intent = Intent(context, ClipSyncForegroundService::class.java)
                    .setAction(ACTION_AUTO_CLIP_TEXT)
                    .putExtra(EXTRA_TEXT, text)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
                true
            } catch (_: Throwable) {
                false
            }
        }

        fun start(context: Context) {
            val intent = Intent(context, ClipSyncForegroundService::class.java).setAction(ACTION_START)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, ClipSyncForegroundService::class.java))
            AppConfig.setServiceEnabled(context, false)
        }
    }
}
