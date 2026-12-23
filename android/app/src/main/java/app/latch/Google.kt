package app.latch

import android.accounts.Account
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import app.latch.core.Core
import app.latch.core.Tokens
import com.google.android.gms.auth.api.identity.AuthorizationRequest
import com.google.android.gms.auth.api.identity.AuthorizationResult
import com.google.android.gms.auth.api.identity.ClearTokenRequest
import com.google.android.gms.auth.api.identity.Identity
import com.google.android.gms.common.api.ApiException
import com.google.android.gms.common.api.CommonStatusCodes
import com.google.android.gms.common.api.Scope
import com.google.android.gms.tasks.Task
import com.google.android.gms.tasks.Tasks
import java.util.concurrent.ExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

/**
 * Access to Latch's own hidden folder in the user's Google Drive. Android does
 * the signing in and keeps it; Latch only ever gets short-lived tokens.
 */
class Google(private val context: Context, val testAddress: String) : Tokens {
    /** The account to use, once known. */
    @Volatile var email = ""
    @Volatile private var last = ""
    /** From a sign-in whose account is not known yet. */
    @Volatile private var first = ""

    private val client by lazy { Identity.getAuthorizationClient(context) }

    private fun request(email: String, choose: Boolean = false) = AuthorizationRequest.builder()
        .setRequestedScopes(listOf(Scope(FOLDER)))
        .apply { if (choose) setPrompt(AuthorizationRequest.Prompt.SELECT_ACCOUNT) }
        .apply { if (email.isNotEmpty()) setAccount(Account(email, "com.google")) }
        .build()

    /** Called by the core, on its own threads. */
    override fun token(renew: Boolean): String {
        if (testAddress.isNotEmpty()) return TestHooks.token(testAddress).ifEmpty { throw Exception(Core.SignedOut) }
        if (email.isEmpty() && first.isNotEmpty() && !renew) return first
        if (renew && last.isNotEmpty()) runCatching { wait(client.clearToken(ClearTokenRequest.builder().setToken(last).build())) }
        val result = wait(client.authorize(request(email)))
        // Google wants to show something, so the user has to be involved.
        if (result.hasResolution()) throw Exception(Core.SignedOut)
        return (result.accessToken ?: throw Exception(Core.SignedOut)).also { last = it }
    }

    /**
     * Asks for access, to [account] or to one that the user chooses. Returns what
     * to show to the user, or null if access was granted before. Blocks; not for
     * the main thread.
     */
    fun ask(account: String): PendingIntent? {
        if (testAddress.isNotEmpty()) return null
        val result = wait(client.authorize(request(account, choose = account.isEmpty())))
        if (result.hasResolution()) return result.pendingIntent
        first = result.accessToken.orEmpty()
        return null
    }

    /** Checks the answer to [ask]. */
    fun answered(data: Intent?) {
        val result: AuthorizationResult = client.getAuthorizationResultFromIntent(data)
        if (FOLDER !in result.grantedScopes) throw Problem("no-access", "Latch needs that permission to reach its own folder in Google Drive")
        first = result.accessToken.orEmpty()
    }

    private fun <T> wait(task: Task<T>): T = try {
        Tasks.await(task, 45, TimeUnit.SECONDS)
    } catch (e: ExecutionException) {
        val cause = e.cause
        throw if (cause is ApiException && cause.statusCode in passing) Exception(Core.Offline) else cause ?: e
    } catch (_: TimeoutException) {
        throw Exception(Core.Offline)
    }

    private companion object {
        const val FOLDER = "https://www.googleapis.com/auth/drive.appdata"
        val passing = setOf(CommonStatusCodes.NETWORK_ERROR, CommonStatusCodes.TIMEOUT)
    }
}
