package com.clipdav.app.sync

import android.content.Context
import android.provider.Settings
import com.clipdav.app.clipboard.ShizukuClipboardManager
import com.clipdav.app.clipboard.SystemClipboardHelper
import com.clipdav.app.config.AppConfig
import com.clipdav.app.crypto.ClipCrypto
import com.clipdav.app.protocol.ClipProtocol
import com.clipdav.app.service.ClipAccessibilityService
import com.clipdav.app.webdav.PullResult
import com.clipdav.app.webdav.RateLimitException
import com.clipdav.app.webdav.WebDavClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.nio.charset.StandardCharsets

data class SyncStatusSnapshot(
    val running: Boolean = false,
    val paused: Boolean = false,
    val shizukuActive: Boolean = false,
    val accessibilityAutoActive: Boolean = false,
    val summary: String = "Idle",
    val preview: String = ""
)

class AndroidSyncEngine(
    private val context: Context,
    private val shizuku: ShizukuClipboardManager,
    private val systemClipboard: SystemClipboardHelper,
    private val onStatusChanged: (SyncStatusSnapshot) -> Unit
) {
    private val stateMutex = Mutex()

    @Volatile
    private var config: AppConfig = AppConfig.load(context)

    @Volatile
    private var client: WebDavClient? = null

    @Volatile
    private var crypto: ClipCrypto? = null

    @Volatile
    private var paused: Boolean = false

    @Volatile
    private var screenInteractive: Boolean = true

    @Volatile
    private var lastETag: String? = null

    @Volatile
    private var lastLocalHash: String = ""

    @Volatile
    private var lastRemoteHash: String = ""

    @Volatile
    private var backoffSec: Long = 0

    @Volatile
    private var nextAllowedMs: Long = 0

    @Volatile
    private var lastPreview: String = ""

    @Volatile
    private var lastSummary: String = "Ready"

    private var scopeJob: Job? = null

    fun start(parentScope: CoroutineScope) {
        stop()
        reloadConfig()
        val job = Job(parentScope.coroutineContext[Job])
        val scope = CoroutineScope(parentScope.coroutineContext + Dispatchers.IO + job)
        scopeJob = job

        shizuku.ensureBound()

        // Seed initial local hash if Shizuku can read clipboard.
        shizuku.readText()?.let { initial ->
            if (initial.isNotEmpty()) {
                lastLocalHash = ClipCrypto.sha256Hex(initial)
            }
        }

        scope.launch {
            pullOnce()
            while (isActive) {
                val intervalMs = (config.pollIntervalSec.coerceAtLeast(1) * 1000L)
                delay(intervalMs)
                if (screenInteractive && !paused) {
                    pullOnce()
                }
            }
        }

        scope.launch {
            while (isActive) {
                if (screenInteractive && !paused && shizuku.ensureBound()) {
                    val clip = shizuku.readText()
                    if (!clip.isNullOrEmpty()) {
                        pushTextIfNew(clip)
                    }
                }
                delay(1200L)
            }
        }
    }

    fun stop() {
        scopeJob?.cancel()
        scopeJob = null
        emitStatus(running = false)
    }

    fun reloadConfig() {
        val loaded = AppConfig.load(context)
        config = loaded
        crypto = ClipCrypto.create(loaded.secretKey)
        client = if (loaded.isConfigured()) {
            WebDavClient(
                endpoint = loaded.resolveEndpointUrl(),
                username = loaded.username,
                password = loaded.password,
                timeoutSec = loaded.timeoutSec
            )
        } else {
            null
        }
        lastETag = null
        backoffSec = 0
        nextAllowedMs = 0
        lastSummary = if (client == null) "Not configured" else if (paused) "Paused" else "Ready"
        emitStatus(running = scopeJob?.isActive == true)
    }

    fun setScreenInteractive(interactive: Boolean) {
        screenInteractive = interactive
    }

    fun setPaused(pause: Boolean) {
        paused = pause
        lastSummary = if (paused) "Paused" else "Ready"
        emitStatus(running = scopeJob?.isActive == true)
    }

    fun isPaused(): Boolean = paused

    suspend fun pullOnce() {
        val webdav = client ?: return
        if (paused || System.currentTimeMillis() < nextAllowedMs) return

        stateMutex.withLock {
            try {
                when (val res = webdav.pull(lastETag)) {
                    is PullResult.NotModified, is PullResult.NotFound -> {
                        backoffSec = 0
                        nextAllowedMs = 0
                        if (lastSummary.startsWith("Error")) {
                            lastSummary = "Ready"
                            emitStatus(running = scopeJob?.isActive == true)
                        }
                    }
                    is PullResult.Updated -> {
                        backoffSec = 0
                        nextAllowedMs = 0
                        if (!res.etag.isNullOrEmpty()) {
                            lastETag = res.etag
                        }
                        val decoded = ClipProtocol.decodeText(res.body, crypto)
                        val p = decoded.payload
                        if (p.deviceId == config.deviceId ||
                            p.hash == lastLocalHash ||
                            p.hash == lastRemoteHash
                        ) {
                            return
                        }
                        if (decoded.text.isEmpty() ||
                            decoded.text.toByteArray(StandardCharsets.UTF_8).size > config.maxBytes
                        ) {
                            return
                        }

                        lastRemoteHash = p.hash
                        lastLocalHash = p.hash
                        systemClipboard.writeText(decoded.text)
                        lastPreview = makePreview(decoded.text)
                        lastSummary = "Synced (received)"
                        emitStatus(running = scopeJob?.isActive == true)
                    }
                }
            } catch (e: Exception) {
                recordError(e)
            }
        }
    }

    suspend fun uploadTextNow(text: String): Boolean {
        if (text.isEmpty()) return false
        return pushTextIfNew(text, forceUpload = true)
    }

    suspend fun onAutoCapturedText(text: String): Boolean {
        if (text.isEmpty()) return false
        return pushTextIfNew(text, forceUpload = false)
    }

    private suspend fun pushTextIfNew(text: String, forceUpload: Boolean = false): Boolean {
        val webdav = client ?: return false
        if (paused && !forceUpload) return false
        if (!forceUpload && System.currentTimeMillis() < nextAllowedMs) return false
        if (text.toByteArray(StandardCharsets.UTF_8).size > config.maxBytes) return false

        val hash = ClipCrypto.sha256Hex(text)
        if (!forceUpload && (hash == lastRemoteHash || hash == lastLocalHash)) {
            return false
        }

        return stateMutex.withLock {
            if (!forceUpload && (hash == lastRemoteHash || hash == lastLocalHash)) {
                return@withLock false
            }
            try {
                val (json, _) = ClipProtocol.encodeText(config.deviceId, text, crypto)
                val newTag = webdav.push(json)
                if (!newTag.isNullOrEmpty()) {
                    lastETag = newTag
                }
                lastLocalHash = hash
                backoffSec = 0
                nextAllowedMs = 0
                lastPreview = makePreview(text)
                lastSummary = "Synced (uploaded)"
                emitStatus(running = scopeJob?.isActive == true)
                true
            } catch (e: Exception) {
                recordError(e)
                false
            }
        }
    }

    private fun recordError(e: Exception) {
        val waitSec = if (e is RateLimitException) {
            e.retryAfterSec
        } else {
            val next = if (backoffSec <= 0) 5L else (backoffSec * 2).coerceAtMost(60L)
            backoffSec = next
            next
        }
        nextAllowedMs = System.currentTimeMillis() + waitSec * 1000L
        lastSummary = "Error: ${e.message ?: "sync failed"}"
        emitStatus(running = scopeJob?.isActive == true)
    }

    private fun emitStatus(running: Boolean) {
        val accessAuto = ClipAccessibilityService.isRunning && Settings.canDrawOverlays(context)
        onStatusChanged(
            SyncStatusSnapshot(
                running = running,
                paused = paused,
                shizukuActive = shizuku.isReady(),
                accessibilityAutoActive = accessAuto,
                summary = lastSummary,
                preview = lastPreview
            )
        )
    }

    private fun makePreview(text: String): String {
        val single = text.replace('\n', ' ').trim()
        return if (single.length > 40) single.substring(0, 40) + "..." else single
    }
}
