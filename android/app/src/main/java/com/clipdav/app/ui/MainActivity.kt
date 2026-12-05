package com.clipdav.app.ui

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updatePadding
import com.clipdav.app.R
import com.clipdav.app.config.AppConfig
import com.clipdav.app.databinding.ActivityMainBinding
import com.clipdav.app.service.ClipAccessibilityService
import com.clipdav.app.service.ClipSyncForegroundService
import com.clipdav.app.sync.SyncStatusSnapshot
import com.clipdav.app.webdav.WebDavClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private val uiScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private val notifPermissionLauncher =
        registerForActivityResult(ActivityResultContracts.RequestPermission()) {
            startSyncServiceIfReady()
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        WindowCompat.getInsetsController(window, window.decorView).isAppearanceLightStatusBars = false
        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)

        ViewCompat.setOnApplyWindowInsetsListener(binding.root) { _, insets ->
            val sysBars = insets.getInsets(WindowInsetsCompat.Type.systemBars())
            val ime = insets.getInsets(WindowInsetsCompat.Type.ime())
            binding.topBarContainer.updatePadding(
                top = sysBars.top,
                left = sysBars.left,
                right = sysBars.right
            )
            binding.scrollView.updatePadding(
                left = sysBars.left,
                right = sysBars.right,
                bottom = maxOf(sysBars.bottom, ime.bottom)
            )
            insets
        }

        loadConfigIntoViews()
        bindListeners()
        refreshAutoModeStatus()
        refreshBatteryStatus()
        refreshServiceButton()

        uiScope.launch {
            ClipSyncForegroundService.statusFlow.collect { snapshot ->
                refreshServiceButton(snapshot)
            }
        }
    }

    override fun onDestroy() {
        uiScope.cancel()
        super.onDestroy()
    }

    override fun onResume() {
        super.onResume()
        refreshAutoModeStatus()
        refreshBatteryStatus()
        refreshServiceButton()
        if (ClipSyncForegroundService.latestSnapshot.running) {
            startService(
                Intent(this, ClipSyncForegroundService::class.java)
                    .setAction(ClipSyncForegroundService.ACTION_RELOAD_CONFIG)
            )
        }
    }

    private fun loadConfigIntoViews() {
        val cfg = AppConfig.load(this)
        binding.etWebdavUrl.setText(cfg.webdavUrl)
        binding.etUsername.setText(cfg.username)
        binding.etPassword.setText(cfg.password)
        binding.etSecretKey.setText(cfg.secretKey)
        binding.etPollInterval.setText(cfg.pollIntervalSec.toString())
        binding.switchBootAutoStart.isChecked = cfg.autoStartOnBoot
        binding.tvDeviceId.text = getString(R.string.label_device_id_value, cfg.deviceId)
    }

    private fun collectConfigFromViews(): AppConfig {
        val prev = AppConfig.load(this)
        val poll = binding.etPollInterval.text?.toString()?.trim()?.toIntOrNull()
            ?: AppConfig.DEFAULT_POLL_INTERVAL_SEC
        return prev.copy(
            webdavUrl = binding.etWebdavUrl.text?.toString()?.trim().orEmpty(),
            username = binding.etUsername.text?.toString()?.trim().orEmpty(),
            password = binding.etPassword.text?.toString().orEmpty(),
            secretKey = binding.etSecretKey.text?.toString().orEmpty(),
            pollIntervalSec = poll.coerceAtLeast(1),
            autoStartOnBoot = binding.switchBootAutoStart.isChecked
        )
    }

    private fun saveCurrentConfig(): AppConfig {
        val cfg = collectConfigFromViews()
        AppConfig.save(this, cfg)
        if (ClipSyncForegroundService.latestSnapshot.running) {
            startService(
                Intent(this, ClipSyncForegroundService::class.java)
                    .setAction(ClipSyncForegroundService.ACTION_RELOAD_CONFIG)
            )
        }
        return cfg
    }

    private fun bindListeners() {
        binding.btnSaveConfig.setOnClickListener {
            saveCurrentConfig()
            Toast.makeText(this, R.string.toast_saved, Toast.LENGTH_SHORT).show()
        }

        binding.btnTestConnection.setOnClickListener {
            val cfg = saveCurrentConfig()
            if (!cfg.isConfigured()) {
                Toast.makeText(this, R.string.toast_invalid_url, Toast.LENGTH_SHORT).show()
                return@setOnClickListener
            }
            binding.btnTestConnection.isEnabled = false
            uiScope.launch {
                val err = withContext(Dispatchers.IO) {
                    try {
                        WebDavClient(
                            cfg.resolveEndpointUrl(),
                            cfg.username,
                            cfg.password,
                            cfg.timeoutSec
                        ).testConnection()
                        null
                    } catch (e: Exception) {
                        e.message ?: e.javaClass.simpleName
                    }
                }
                binding.btnTestConnection.isEnabled = true
                if (err == null) {
                    Toast.makeText(this@MainActivity, R.string.toast_connection_ok, Toast.LENGTH_SHORT).show()
                } else {
                    Toast.makeText(this@MainActivity, err, Toast.LENGTH_LONG).show()
                }
            }
        }

        binding.btnGrantOverlay.setOnClickListener {
            val intent = Intent(
                Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                Uri.parse("package:$packageName")
            )
            startActivity(intent)
        }

        binding.btnOpenAccessibility.setOnClickListener {
            startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
        }

        binding.btnBatteryWhitelist.setOnClickListener {
            try {
                startActivity(
                    Intent(
                        Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                        Uri.parse("package:$packageName")
                    )
                )
            } catch (_: Throwable) {
                try {
                    startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                } catch (_: Throwable) {
                }
            }
        }

        binding.btnToggleService.setOnClickListener {
            if (ClipSyncForegroundService.latestSnapshot.running) {
                ClipSyncForegroundService.stop(this)
                refreshServiceButton()
            } else {
                val cfg = saveCurrentConfig()
                if (!cfg.isConfigured()) {
                    Toast.makeText(this, R.string.toast_invalid_url, Toast.LENGTH_SHORT).show()
                    return@setOnClickListener
                }
                ensureNotificationPermissionAndStart()
            }
        }
    }

    private fun ensureNotificationPermissionAndStart() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notifPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            startSyncServiceIfReady()
        }
    }

    private fun startSyncServiceIfReady() {
        ClipSyncForegroundService.start(this)
    }

    private fun refreshAutoModeStatus() {
        val overlayOk = Settings.canDrawOverlays(this)
        val accessOk = ClipAccessibilityService.isRunning
        val textRes = when {
            overlayOk && accessOk -> R.string.auto_mode_ready
            accessOk && !overlayOk -> R.string.auto_mode_need_overlay
            overlayOk && !accessOk -> R.string.auto_mode_need_access
            else -> R.string.auto_mode_off
        }
        binding.tvAutoModeStatus.setText(textRes)
        val dotColorRes = if (overlayOk && accessOk) R.color.status_green else R.color.status_amber
        ViewCompat.setBackgroundTintList(
            binding.viewAutoDot,
            ColorStateList.valueOf(ContextCompat.getColor(this, dotColorRes))
        )
    }

    private fun refreshBatteryStatus() {
        val pm = getSystemService(Context.POWER_SERVICE) as? PowerManager
        val ignoring = pm?.isIgnoringBatteryOptimizations(packageName) == true
        binding.tvBatteryStatus.setText(
            if (ignoring) R.string.battery_status_ok else R.string.battery_status_needed
        )
        val dotColorRes = if (ignoring) R.color.status_green else R.color.status_amber
        ViewCompat.setBackgroundTintList(
            binding.viewBatteryDot,
            ColorStateList.valueOf(ContextCompat.getColor(this, dotColorRes))
        )
    }

    private fun refreshServiceButton(
        snapshot: SyncStatusSnapshot = ClipSyncForegroundService.latestSnapshot
    ) {
        val running = snapshot.running
        binding.btnToggleService.setText(
            if (running) R.string.btn_stop_service else R.string.btn_start_service
        )
        binding.tvServiceStatus.text = if (running) {
            getString(R.string.service_status_running, snapshot.summary)
        } else {
            getString(R.string.service_status_stopped)
        }
        val dotColorRes = when {
            !running || snapshot.paused -> R.color.status_amber
            snapshot.summary == "同步失败" -> R.color.status_red
            else -> R.color.status_green
        }
        ViewCompat.setBackgroundTintList(
            binding.viewServiceDot,
            ColorStateList.valueOf(ContextCompat.getColor(this, dotColorRes))
        )
    }
}
