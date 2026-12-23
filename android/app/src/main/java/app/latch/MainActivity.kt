package app.latch

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.hardware.biometrics.BiometricManager.Authenticators.BIOMETRIC_STRONG
import android.hardware.biometrics.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import android.hardware.biometrics.BiometricPrompt
import android.os.Bundle
import android.os.CancellationSignal
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.LaunchedEffect
import app.latch.ui.LatchTheme
import app.latch.ui.Root
import javax.crypto.Cipher
import kotlin.coroutines.resume
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.suspendCancellableCoroutine

class MainActivity : ComponentActivity(), Host {
    private val model: LatchViewModel by viewModels()
    private var answer: CompletableDeferred<Intent?>? = null
    private val launcher = registerForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { result ->
        answer?.complete(if (result.resultCode == RESULT_OK) result.data else null)
    }
    private val screenOff = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = model.lock()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        protectScreen()
        registerReceiver(screenOff, IntentFilter(Intent.ACTION_SCREEN_OFF))
        setContent {
            val dark = isSystemInDarkTheme()
            LaunchedEffect(dark) { enableEdgeToEdge() } // the colors of the status bar
            LaunchedEffect(model.screenshots) { protectScreen() }
            LatchTheme { Root(model, this) }
        }
    }

    override fun onStart() {
        super.onStart()
        model.shown()
    }

    /** Blocks screenshots and keeps codes out of the list of recent apps. */
    private fun protectScreen() {
        val secure = WindowManager.LayoutParams.FLAG_SECURE
        if (model.screenshots) window.clearFlags(secure) else window.addFlags(secure)
    }

    override fun onStop() {
        super.onStop()
        model.hidden()
    }

    override fun onDestroy() {
        unregisterReceiver(screenOff)
        super.onDestroy()
    }

    override suspend fun authenticate(title: String, cipher: Cipher): Cipher? = suspendCancellableCoroutine { next ->
        val cancel = CancellationSignal()
        next.invokeOnCancellation { cancel.cancel() }
        BiometricPrompt.Builder(this)
            .setTitle(title)
            .setAllowedAuthenticators(BIOMETRIC_STRONG or DEVICE_CREDENTIAL)
            .build()
            .authenticate(BiometricPrompt.CryptoObject(cipher), cancel, mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    if (next.isActive) next.resume(result.cryptoObject?.cipher)
                }

                // Also called when the user cancels.
                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    if (next.isActive) next.resume(null)
                }
            })
    }

    override suspend fun show(intent: PendingIntent): Intent? {
        val waiting = CompletableDeferred<Intent?>()
        answer = waiting
        launcher.launch(IntentSenderRequest.Builder(intent.intentSender).build())
        return waiting.await()
    }
}
