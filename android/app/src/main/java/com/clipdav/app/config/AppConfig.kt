package com.clipdav.app.config

import android.content.Context
import android.content.SharedPreferences
import java.net.URI
import java.security.SecureRandom

data class AppConfig(
    val webdavUrl: String = "",
    val username: String = "",
    val password: String = "",
    val secretKey: String = "",
    val deviceId: String = "",
    val pollIntervalSec: Int = DEFAULT_POLL_INTERVAL_SEC,
    val maxBytes: Int = DEFAULT_MAX_BYTES,
    val timeoutSec: Int = DEFAULT_TIMEOUT_SEC,
    val autoStartOnBoot: Boolean = true,
    val serviceEnabled: Boolean = false
) {
    fun isConfigured(): Boolean {
        val raw = webdavUrl.trim()
        if (raw.isEmpty()) return false
        return try {
            val uri = URI(raw)
            (uri.scheme == "http" || uri.scheme == "https") && !uri.host.isNullOrBlank()
        } catch (_: Exception) {
            false
        }
    }

    fun resolveEndpointUrl(): String {
        val raw = webdavUrl.trim()
        require(raw.isNotEmpty()) { "WebDAV URL is empty" }
        val uri = URI(raw)
        require((uri.scheme == "http" || uri.scheme == "https") && !uri.host.isNullOrBlank()) {
            "Invalid WebDAV URL: $raw"
        }
        if (raw.endsWith("/")) {
            return raw + DEFAULT_FILE_NAME
        }
        val path = uri.path ?: ""
        val lastSeg = path.substringAfterLast('/', path)
        return if (lastSeg.lowercase().endsWith(".json")) {
            raw
        } else {
            "$raw/$DEFAULT_FILE_NAME"
        }
    }

    companion object {
        const val DEFAULT_FILE_NAME = "clipdav-latest.json"
        const val DEFAULT_POLL_INTERVAL_SEC = 5
        const val DEFAULT_MAX_BYTES = 524288
        const val DEFAULT_TIMEOUT_SEC = 10

        private const val PREFS_NAME = "clipdav_prefs"
        private const val KEY_WEBDAV_URL = "webdav_url"
        private const val KEY_USERNAME = "username"
        private const val KEY_PASSWORD = "password"
        private const val KEY_SECRET_KEY = "secret_key"
        private const val KEY_DEVICE_ID = "device_id"
        private const val KEY_POLL_INTERVAL = "poll_interval_sec"
        private const val KEY_MAX_BYTES = "max_bytes"
        private const val KEY_TIMEOUT_SEC = "timeout_sec"
        private const val KEY_AUTO_BOOT = "auto_start_on_boot"
        private const val KEY_SERVICE_ENABLED = "service_enabled"

        private fun prefs(context: Context): SharedPreferences =
            context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

        fun load(context: Context): AppConfig {
            val sp = prefs(context)
            var devId = sp.getString(KEY_DEVICE_ID, "")?.trim().orEmpty()
            if (devId.isEmpty()) {
                devId = generateDeviceId()
                sp.edit().putString(KEY_DEVICE_ID, devId).apply()
            }
            return AppConfig(
                webdavUrl = sp.getString(KEY_WEBDAV_URL, "")?.trim().orEmpty(),
                username = sp.getString(KEY_USERNAME, "")?.trim().orEmpty(),
                password = sp.getString(KEY_PASSWORD, "").orEmpty(),
                secretKey = sp.getString(KEY_SECRET_KEY, "").orEmpty(),
                deviceId = devId,
                pollIntervalSec = sp.getInt(KEY_POLL_INTERVAL, DEFAULT_POLL_INTERVAL_SEC).coerceAtLeast(1),
                maxBytes = sp.getInt(KEY_MAX_BYTES, DEFAULT_MAX_BYTES).coerceAtLeast(1024),
                timeoutSec = sp.getInt(KEY_TIMEOUT_SEC, DEFAULT_TIMEOUT_SEC).coerceAtLeast(3),
                autoStartOnBoot = sp.getBoolean(KEY_AUTO_BOOT, true),
                serviceEnabled = sp.getBoolean(KEY_SERVICE_ENABLED, false)
            )
        }

        fun save(context: Context, cfg: AppConfig) {
            val sp = prefs(context)
            val devId = cfg.deviceId.trim().ifEmpty { generateDeviceId() }
            sp.edit()
                .putString(KEY_WEBDAV_URL, cfg.webdavUrl.trim())
                .putString(KEY_USERNAME, cfg.username.trim())
                .putString(KEY_PASSWORD, cfg.password)
                .putString(KEY_SECRET_KEY, cfg.secretKey)
                .putString(KEY_DEVICE_ID, devId)
                .putInt(KEY_POLL_INTERVAL, cfg.pollIntervalSec.coerceAtLeast(1))
                .putInt(KEY_MAX_BYTES, cfg.maxBytes.coerceAtLeast(1024))
                .putInt(KEY_TIMEOUT_SEC, cfg.timeoutSec.coerceAtLeast(3))
                .putBoolean(KEY_AUTO_BOOT, cfg.autoStartOnBoot)
                .putBoolean(KEY_SERVICE_ENABLED, cfg.serviceEnabled)
                .apply()
        }

        fun setServiceEnabled(context: Context, enabled: Boolean) {
            prefs(context).edit().putBoolean(KEY_SERVICE_ENABLED, enabled).apply()
        }

        private fun generateDeviceId(): String {
            val bytes = ByteArray(4)
            SecureRandom().nextBytes(bytes)
            val hex = bytes.joinToString("") { "%02x".format(it) }
            return "android-$hex"
        }
    }
}
