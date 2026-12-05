package com.clipdav.app.crypto

import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

class ClipCrypto private constructor(private val aesKey: SecretKeySpec) {

    fun encrypt(plaintext: String): Pair<String, String> {
        val nonce = ByteArray(NONCE_SIZE)
        SecureRandom().nextBytes(nonce)
        return encryptWithNonce(plaintext, nonce)
    }

    fun encryptWithNonce(plaintext: String, nonce: ByteArray): Pair<String, String> {
        require(nonce.size == NONCE_SIZE) { "Nonce must be $NONCE_SIZE bytes" }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, aesKey, GCMParameterSpec(TAG_BITS, nonce))
        val sealed = cipher.doFinal(plaintext.toByteArray(StandardCharsets.UTF_8))
        val encoder = Base64.getEncoder()
        return encoder.encodeToString(nonce) to encoder.encodeToString(sealed)
    }

    fun decrypt(nonceB64: String, contentB64: String): String {
        val decoder = Base64.getDecoder()
        val nonce = decoder.decode(nonceB64)
        require(nonce.size == NONCE_SIZE) { "Invalid nonce size: ${nonce.size}" }
        val sealed = decoder.decode(contentB64)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, aesKey, GCMParameterSpec(TAG_BITS, nonce))
        val plain = cipher.doFinal(sealed)
        return String(plain, StandardCharsets.UTF_8)
    }

    companion object {
        private const val KDF_SALT = "clipdav-kdf-v1"
        private const val KDF_ITERATIONS = 100000
        private const val KEY_BITS = 256
        private const val NONCE_SIZE = 12
        private const val TAG_BITS = 128

        fun create(secretKey: String): ClipCrypto? {
            if (secretKey.isEmpty()) return null
            val factory = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
            val spec = PBEKeySpec(
                secretKey.toCharArray(),
                KDF_SALT.toByteArray(StandardCharsets.UTF_8),
                KDF_ITERATIONS,
                KEY_BITS
            )
            val keyBytes = factory.generateSecret(spec).encoded
            return ClipCrypto(SecretKeySpec(keyBytes, "AES"))
        }

        fun sha256Hex(text: String): String {
            val digest = MessageDigest.getInstance("SHA-256")
                .digest(text.toByteArray(StandardCharsets.UTF_8))
            return digest.joinToString("") { "%02x".format(it) }
        }
    }
}
