package com.clipdav.app.webdav

import okhttp3.Credentials
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.nio.charset.StandardCharsets
import java.util.concurrent.TimeUnit

sealed class PullResult {
    data class Updated(val body: String, val etag: String?) : PullResult()
    data object NotModified : PullResult()
    data object NotFound : PullResult()
}

class RateLimitException(val retryAfterSec: Long) : IOException("WebDAV rate limited (429)")

class WebDavHttpException(val code: Int, message: String) : IOException("WebDAV HTTP $code: $message")

class WebDavClient(
    private val endpoint: String,
    private val username: String,
    private val password: String,
    timeoutSec: Int = 10
) {
    private val httpClient = OkHttpClient.Builder()
        .connectTimeout(timeoutSec.toLong(), TimeUnit.SECONDS)
        .readTimeout(timeoutSec.toLong(), TimeUnit.SECONDS)
        .writeTimeout(timeoutSec.toLong(), TimeUnit.SECONDS)
        .build()

    private val authHeader: String? =
        if (username.isNotEmpty() || password.isNotEmpty()) {
            Credentials.basic(username, password, StandardCharsets.UTF_8)
        } else {
            null
        }

    fun pull(lastETag: String?): PullResult {
        val builder = Request.Builder()
            .url(endpoint)
            .get()
            .header("User-Agent", "ClipDav-Android/1.0")
        authHeader?.let { builder.header("Authorization", it) }
        if (!lastETag.isNullOrEmpty()) {
            builder.header("If-None-Match", lastETag)
        }

        httpClient.newCall(builder.build()).execute().use { resp ->
            return when (resp.code) {
                304 -> PullResult.NotModified
                404 -> PullResult.NotFound
                429 -> throw RateLimitException(parseRetryAfter(resp.header("Retry-After")))
                200 -> PullResult.Updated(
                    body = resp.body?.string().orEmpty(),
                    etag = resp.header("ETag")
                )
                else -> throw WebDavHttpException(resp.code, resp.message)
            }
        }
    }

    fun push(rawJson: String): String? {
        val body = rawJson.toRequestBody("application/json; charset=utf-8".toMediaType())
        val builder = Request.Builder()
            .url(endpoint)
            .put(body)
            .header("User-Agent", "ClipDav-Android/1.0")
        authHeader?.let { builder.header("Authorization", it) }

        httpClient.newCall(builder.build()).execute().use { resp ->
            return when (resp.code) {
                200, 201, 204 -> resp.header("ETag")
                429 -> throw RateLimitException(parseRetryAfter(resp.header("Retry-After")))
                else -> throw WebDavHttpException(resp.code, resp.message)
            }
        }
    }

    fun testConnection() {
        val result = pull(null)
        if (result is PullResult.NotFound) {
            val parent = parentUrl(endpoint)
            val builder = Request.Builder()
                .url(parent)
                .method("OPTIONS", null)
                .header("User-Agent", "ClipDav-Android/1.0")
            authHeader?.let { builder.header("Authorization", it) }
            httpClient.newCall(builder.build()).execute().use { resp ->
                if (resp.code == 401 || resp.code == 403) {
                    throw WebDavHttpException(resp.code, resp.message)
                }
            }
        }
    }

    private fun parentUrl(raw: String): String {
        val idx = raw.lastIndexOf('/')
        return if (idx <= "https://".length) raw else raw.substring(0, idx + 1)
    }

    private fun parseRetryAfter(header: String?): Long {
        val secs = header?.trim()?.toLongOrNull()
        return if (secs != null && secs > 0) secs.coerceAtMost(60) else 30L
    }
}
