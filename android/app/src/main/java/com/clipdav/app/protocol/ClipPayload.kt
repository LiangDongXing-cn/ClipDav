package com.clipdav.app.protocol

import com.clipdav.app.crypto.ClipCrypto
import org.json.JSONObject

data class ClipPayload(
    val version: Int,
    val encrypted: Boolean,
    val type: String,
    val deviceId: String,
    val timestamp: Long,
    val hash: String,
    val nonce: String,
    val content: String
)

data class DecodedPayload(
    val text: String,
    val payload: ClipPayload
)

object ClipProtocol {
    const val VERSION = 1
    const val TYPE_TEXT = "text"

    fun encodeText(deviceId: String, text: String, crypto: ClipCrypto?): Pair<String, ClipPayload> {
        val hash = ClipCrypto.sha256Hex(text)
        val encrypted = crypto != null
        val (nonce, content) = if (crypto != null) {
            crypto.encrypt(text)
        } else {
            "" to text
        }
        val payload = ClipPayload(
            version = VERSION,
            encrypted = encrypted,
            type = TYPE_TEXT,
            deviceId = deviceId,
            timestamp = System.currentTimeMillis(),
            hash = hash,
            nonce = nonce,
            content = content
        )
        val json = JSONObject().apply {
            put("version", payload.version)
            put("encrypted", payload.encrypted)
            put("type", payload.type)
            put("device_id", payload.deviceId)
            put("timestamp", payload.timestamp)
            put("hash", payload.hash)
            put("nonce", payload.nonce)
            put("content", payload.content)
        }
        return json.toString() to payload
    }

    fun decodeText(rawJson: String, crypto: ClipCrypto?): DecodedPayload {
        val obj = JSONObject(rawJson)
        val version = obj.optInt("version", -1)
        require(version == VERSION) { "Unsupported payload version: $version" }
        val type = obj.optString("type", "")
        require(type == TYPE_TEXT) { "Unsupported payload type: $type" }

        val encrypted = obj.optBoolean("encrypted", false)
        val deviceId = obj.optString("device_id", "")
        val timestamp = obj.optLong("timestamp", 0L)
        var hash = obj.optString("hash", "")
        val nonce = obj.optString("nonce", "")
        val content = obj.optString("content", "")

        val text = if (encrypted) {
            requireNotNull(crypto) { "Remote payload is encrypted; configure secret_key" }
            crypto.decrypt(nonce, content)
        } else {
            content
        }

        val actualHash = ClipCrypto.sha256Hex(text)
        if (hash.isNotEmpty() && hash != actualHash) {
            error("Payload hash mismatch")
        }
        if (hash.isEmpty()) {
            hash = actualHash
        }

        return DecodedPayload(
            text = text,
            payload = ClipPayload(
                version = version,
                encrypted = encrypted,
                type = type,
                deviceId = deviceId,
                timestamp = timestamp,
                hash = hash,
                nonce = nonce,
                content = content
            )
        )
    }
}
