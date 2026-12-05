package com.clipdav.app

import com.clipdav.app.crypto.ClipCrypto
import com.clipdav.app.protocol.ClipProtocol
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CryptoProtocolCompatTest {

    @Test
    fun matchesGoVectorByteForByte() {
        val crypto = ClipCrypto.create("clipdav-test-secret")!!
        val nonce = byteArrayOf(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11)
        val plaintext = "Hello 剪贴板 🚀"

        val (nonceB64, ctB64) = crypto.encryptWithNonce(plaintext, nonce)
        val sha256 = ClipCrypto.sha256Hex(plaintext)

        assertEquals("AAECAwQFBgcICQoL", nonceB64)
        assertEquals("piYDFgczZdT0Zdm/gOMnhlQj8iwq9ArsYqq1LnEGKRgNmr7H", ctB64)
        assertEquals("8f74166457f3eef7eec6271b56d5b27bc76b5d87f253a400a28dcf65ec1f2597", sha256)

        val decrypted = crypto.decrypt(nonceB64, ctB64)
        assertEquals(plaintext, decrypted)
    }

    @Test
    fun protocolEnvelopeRoundTrip() {
        val crypto = ClipCrypto.create("my-key")!!
        val (json, encoded) = ClipProtocol.encodeText("android-1234", "Sync 内容", crypto)
        assertTrue(encoded.encrypted)

        val decoded = ClipProtocol.decodeText(json, crypto)
        assertEquals("Sync 内容", decoded.text)
        assertEquals("android-1234", decoded.payload.deviceId)

        val (plainJson, plainEncoded) = ClipProtocol.encodeText("win-1", "plain", null)
        assertFalse(plainEncoded.encrypted)
        assertEquals("plain", ClipProtocol.decodeText(plainJson, null).text)
    }
}
