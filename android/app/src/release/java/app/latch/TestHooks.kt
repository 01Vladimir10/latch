package app.latch

import android.content.Context

/** Debug builds can replace Google for tests. Release builds cannot. */
object TestHooks {
    fun google(@Suppress("UNUSED_PARAMETER") context: Context): String = ""
    fun token(@Suppress("UNUSED_PARAMETER") google: String): String = error("not a test build")
}
