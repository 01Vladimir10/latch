package app.latch

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import java.io.File
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Keeps the random secret that opens the vault. It is stored encrypted with a
 * key that never leaves the phone's secure hardware, and the hardware only uses
 * that key right after a fingerprint, face or screen lock check.
 */
class KeyBox(context: Context) {
    private val file = File(context.filesDir, "secret")
    private val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    /** Thrown when the key is gone, for example because the screen lock was removed. */
    class Lost : Exception("The screen lock of this phone was removed or reset")

    /** A cipher for [save]; it works once the user has been checked. */
    fun cipherForSaving(): Cipher {
        clear()
        val key = try {
            generate(strongBox = true)
        } catch (_: StrongBoxUnavailableException) {
            generate(strongBox = false)
        }
        return Cipher.getInstance(TRANSFORMATION).apply { init(Cipher.ENCRYPT_MODE, key) }
    }

    fun save(cipher: Cipher, secret: ByteArray) {
        val box = cipher.iv + cipher.doFinal(secret)
        check(cipher.iv.size == IV_LENGTH)
        val temporary = File(file.path + ".tmp")
        temporary.outputStream().use {
            it.write(box)
            it.fd.sync()
        }
        check(temporary.renameTo(file)) { "The key could not be stored" }
    }

    /** A cipher for [open]; it works once the user has been checked. */
    fun cipherForOpening(): Cipher {
        val key = store.getKey(ALIAS, null) as SecretKey? ?: throw Lost()
        val box = if (file.exists()) file.readBytes() else throw Lost()
        if (box.size <= IV_LENGTH) throw Lost()
        return Cipher.getInstance(TRANSFORMATION).apply {
            try {
                init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, box, 0, IV_LENGTH))
            } catch (_: KeyPermanentlyInvalidatedException) {
                throw Lost()
            }
        }
    }

    fun open(cipher: Cipher): ByteArray = file.readBytes().let { cipher.doFinal(it, IV_LENGTH, it.size - IV_LENGTH) }

    fun clear() {
        file.delete()
        store.deleteEntry(ALIAS)
    }

    private fun generate(strongBox: Boolean): SecretKey {
        val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setUserAuthenticationRequired(true)
            // 0 seconds: every use needs its own check.
            .setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG or KeyProperties.AUTH_DEVICE_CREDENTIAL)
            .setIsStrongBoxBacked(strongBox)
            .build()
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(spec)
            generateKey()
        }
    }

    companion object {
        private const val ALIAS = "latch-vault"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val IV_LENGTH = 12

        fun newSecret() = ByteArray(32).also { SecureRandom().nextBytes(it) }
    }
}
