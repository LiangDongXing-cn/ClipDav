package com.clipdav.app.ui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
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
import com.clipdav.app.clipboard.ShizukuClipboardManager
import com.clipdav.app.config.AppConfig
import com.clipdav.app.databinding.ActivityMainBinding
import com.clipdav.app.service.ClipAccessibilityService
import com.clipdav.app.service.ClipSyncForegroundService
import com.clipdav.app.webdav.WebDavClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import rikka.shizuku.Shizuku

class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private lateinit var shizuku: ShizukuClipboardManager
    private val uiScope = CoroutineScope(Dispatchers.Main.immediate + Job())

    private val shizukuPermissionListener =
        Shizuku.OnRequestPermissionResultListener { requestCode, grantResult ->
            if (requestCode == SHIZUKU_REQ_CODE) {
                refreshShizukuStatus()
                if (grantResult == PackageManager.PERMISSION_GRANTED) {
                    Toast.makeText(this, R.string.toast_shizuku_granted, Toast.LENGTH_SHORT).show()
                }
            }
        }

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

        shizuku = ShizukuClipboardManager(this)
        Shizuku.addRequestPermissionResultListener(shizukuPermissionListener)

        loadConfigIntoViews()
        bindListeners()
        refreshAutoModeStatus()
        refreshShizukuStatus()
        refreshServiceButton()
    }

    override fun onResume() {
        super.onResume()
        refreshAutoModeStatus()
        refreshShizukuStatus()
        refreshServiceButton()
        if (ClipSyncForegroundService.latestSnapshot.running) {
            startService(
                Intent(this, ClipSyncForegroundService::class.java)
                    .setAction(ClipSyncForegroundService.ACTION_RELOAD_CONFIG)
            )
        }
    }

    override fun onDestroy() {
        Shizuku.removeRequestPermissionResultListener(shizukuPermissionListener)
        super.onDestroy()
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

        binding.btnAuthorizeShizuku.setOnClickListener {
            if (!shizuku.isShizukuRunning()) {
                Toast.makeText(this, R.string.toast_shizuku_not_running, Toast.LENGTH_LONG).show()
            } else if (!shizuku.hasPermission()) {
                shizuku.requestPermission(SHIZUKU_REQ_CODE)
            } else {
                shizuku.ensureBound()
                refreshShizukuStatus()
                Toast.makeText(this, R.string.toast_shizuku_granted, Toast.LENGTH_SHORT).show()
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
        binding.root.postDelayed({ refreshServiceButton() }, 250)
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
    }

    private fun refreshShizukuStatus() {
        val text = when {
            !shizuku.isShizukuRunning() -> getString(R.string.shizuku_status_stopped)
            !shizuku.hasPermission() -> getString(R.string.shizuku_status_no_perm)
            else -> getString(R.string.shizuku_status_ready)
        }
        binding.tvShizukuStatus.text = text
    }

    private fun refreshServiceButton() {
        val running = ClipSyncForegroundService.latestSnapshot.running
        binding.btnToggleService.setText(
            if (running) R.string.btn_stop_service else R.string.btn_start_service
        )
        binding.tvServiceStatus.text = if (running) {
            ClipSyncForegroundService.latestSnapshot.summary
        } else {
            getString(R.string.service_status_stopped)
        }
    }

    companion object {
        private const val SHIZUKU_REQ_CODE = 2001
    }
}
