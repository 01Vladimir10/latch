package app.latch

import android.content.Context
import java.io.File
import java.net.URL

/** Lets the end-to-end test replace Google with the one in e2e/google. */
object TestHooks {
    /** The address of the fake Google, or an empty string for the real one. */
    fun google(context: Context): String =
        File(context.filesDir, "test-google").takeIf { it.exists() }?.readText()?.trim().orEmpty()

    fun token(google: String): String = URL("$google/control?do=token").readText()
}
