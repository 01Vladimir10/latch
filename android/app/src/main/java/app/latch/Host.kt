package app.latch

import android.app.PendingIntent
import android.content.Intent
import javax.crypto.Cipher

/** What the app's logic needs from the screen it runs on. */
interface Host {
    /** Checks the user with fingerprint, face or screen lock; null if they cancelled. */
    suspend fun authenticate(title: String, cipher: Cipher): Cipher?

    /** Shows a Google screen and returns its answer; null if the user went back. */
    suspend fun show(intent: PendingIntent): Intent?
}
